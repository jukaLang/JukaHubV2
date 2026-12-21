package main

// telegram_backend.go — the Telegram account client behind the Telegram screen.
//
// It uses gotd, a pure-Go MTProto client, with a real user account: the user
// supplies their own api_id and api_hash from my.telegram.org, signs in with
// their phone number, the code Telegram sends, and their two-step password when
// the account has one. The session is kept in the app data folder with private
// permissions; credentials live in jukauser.json (the API hash encrypted).
//
// Network work runs on goroutines. It never writes screen state directly: every
// result is posted to the main loop with tbxPost, like the other tool screens.

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

const (
	telegramKeyAPIID   = "telegramApiID"
	telegramKeyAPIHash = "telegramApiHash"
	telegramKeyPhone   = "telegramPhone"

	telegramCodeSessionKey = "telegram_api_hash"
)

// telegramSessionPathOverride lets tests point the session store at a temp
// file instead of the real app data folder.
var telegramSessionPathOverride string

func telegramSessionPath() string {
	if telegramSessionPathOverride != "" {
		return telegramSessionPathOverride
	}
	dir, err := P().DataDir()
	if err != nil || dir == "" {
		if userDir, uerr := os.UserConfigDir(); uerr == nil {
			dir = filepath.Join(userDir, "JukaHub")
		} else {
			dir = "."
		}
	}
	return filepath.Join(dir, "telegram-session.json")
}

// telegramFileStorage is gotd's session store: one private JSON file under the
// app data folder. StoreSession writes to a temp file first so a crash cannot
// leave a half-written session.
type telegramFileStorage struct{ path string }

func (s telegramFileStorage) LoadSession(_ context.Context) ([]byte, error) {
	b, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return b, nil
}

func (s telegramFileStorage) StoreSession(_ context.Context, data []byte) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	_ = os.Remove(s.path)
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// ── UI types ──────────────────────────────────────────────────────────────

// telegramChat is one conversation in the chat list or the open chat.
type telegramChat struct {
	Key    string
	Title  string
	Sub    string
	Kind   string
	Unread int
	Peer   tg.InputPeerClass
}

type telegramMessage struct {
	Sender string
	Text   string
	Out    bool
	Date   int
}

const (
	telegramStageSetup      = "setup"
	telegramStageLogin      = "login"
	telegramStageConnecting = "connecting"
	telegramStageCode       = "code"
	telegramStagePassword   = "password"
	telegramStageReady      = "ready"
)

type telegramUIState struct {
	visit tbxVisit
	nav   tbxNav

	stage    string
	busy     bool
	notice   string
	title    string
	username string
	phone    string
	codeHash string
	codeHint string

	chats    []telegramChat
	active   telegramChat
	inChat   bool
	messages []telegramMessage
}

var telegramUI telegramUIState

// ── Credentials ───────────────────────────────────────────────────────────

// telegramCredentials reads the saved API ID, API hash and phone from the user
// config. The API hash is decrypted with the same helper the other API tokens
// use.
func telegramCredentials(c *Config) (apiID int, apiHash, phone string) {
	if c == nil {
		return 0, "", ""
	}
	m := c.Variables.Custom
	if idText, ok := customString(m, telegramKeyAPIID); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(idText)); err == nil && n > 0 {
			apiID = n
		}
	}
	if enc, ok := customString(m, telegramKeyAPIHash); ok && strings.TrimSpace(enc) != "" {
		enc = strings.TrimSpace(enc)
		if strings.HasPrefix(enc, "ENC:") {
			if plain, err := DecryptAPIToken(enc, telegramCodeSessionKey); err == nil {
				apiHash = strings.TrimSpace(plain)
			}
		} else {
			apiHash = enc
		}
	}
	if p, ok := customString(m, telegramKeyPhone); ok {
		phone = cleanTelegramPhone(p)
	}
	return apiID, apiHash, phone
}

func telegramCredsComplete(c *Config) bool {
	id, hash, _ := telegramCredentials(c)
	return id > 0 && hash != ""
}

// telegramSaveSetting writes one value to the live config and to jukauser.json.
func telegramSaveSetting(c *Config, key, value string) {
	if c == nil {
		c = appConfig
	}
	if c == nil {
		return
	}
	setStoreString(c, key, value)
	saveUserConfigDebounced(userConfigFromVariables(c))
	flushPendingUserConfig()
}

// cleanTelegramPhone keeps a leading plus and digits, adding the plus when the
// user typed a bare country-code number.
func cleanTelegramPhone(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		switch {
		case r == '+' && b.Len() == 0:
			b.WriteRune('+')
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		}
	}
	out := b.String()
	if out == "" {
		return ""
	}
	if !strings.HasPrefix(out, "+") {
		out = "+" + out
	}
	return out
}

func telegramPhoneDigits(phone string) string {
	return strings.TrimPrefix(strings.TrimSpace(phone), "+")
}

func telegramPhoneValid(phone string) bool {
	n := len(telegramPhoneDigits(phone))
	return n >= 7 && n <= 15
}

func telegramSessionExists() bool {
	_, err := os.Stat(telegramSessionPath())
	return err == nil
}

// ── Runtime ───────────────────────────────────────────────────────────────

type telegramRuntimeState struct {
	mu         sync.Mutex
	client     *telegram.Client
	ctx        context.Context
	cancel     context.CancelFunc
	connected  chan struct{}
	done       chan struct{}
	runErr     error
	running    bool
	authorized bool
}

var telegramRuntime telegramRuntimeState

// telegramGateway is the subset of the gotd client the screen uses. The real
// implementation wraps *telegram.Client; tests replace the acquire seam with a
// fake gateway to check the sign-in and join logic without a Telegram account.
type telegramGateway interface {
	AuthStatus(ctx context.Context) (*auth.Status, error)
	SendCode(ctx context.Context, phone string, options auth.SendCodeOptions) (tg.AuthSentCodeClass, error)
	SignIn(ctx context.Context, phone, code, codeHash string) (*tg.AuthAuthorization, error)
	Password(ctx context.Context, password string) (*tg.AuthAuthorization, error)
	LogOut(ctx context.Context) error
	Self(ctx context.Context) (*tg.User, error)
	MessagesGetDialogs(ctx context.Context, req *tg.MessagesGetDialogsRequest) (tg.MessagesDialogsClass, error)
	MessagesGetHistory(ctx context.Context, req *tg.MessagesGetHistoryRequest) (tg.MessagesMessagesClass, error)
	MessagesSendMessage(ctx context.Context, req *tg.MessagesSendMessageRequest) (tg.UpdatesClass, error)
	ContactsResolveUsername(ctx context.Context, req *tg.ContactsResolveUsernameRequest) (*tg.ContactsResolvedPeer, error)
	ChannelsJoinChannel(ctx context.Context, req *tg.ChannelsJoinChannelRequest) (tg.MessagesChatInviteJoinResultClass, error)
	MessagesImportChatInvite(ctx context.Context, hash string) (tg.MessagesChatInviteJoinResultClass, error)
}

type telegramRealGateway struct{ client *telegram.Client }

func (g telegramRealGateway) AuthStatus(ctx context.Context) (*auth.Status, error) {
	return g.client.Auth().Status(ctx)
}

func (g telegramRealGateway) SendCode(ctx context.Context, phone string, options auth.SendCodeOptions) (tg.AuthSentCodeClass, error) {
	return g.client.Auth().SendCode(ctx, phone, options)
}

func (g telegramRealGateway) SignIn(ctx context.Context, phone, code, codeHash string) (*tg.AuthAuthorization, error) {
	return g.client.Auth().SignIn(ctx, phone, code, codeHash)
}

func (g telegramRealGateway) Password(ctx context.Context, password string) (*tg.AuthAuthorization, error) {
	return g.client.Auth().Password(ctx, password)
}

func (g telegramRealGateway) LogOut(ctx context.Context) error {
	_, err := g.client.LogOut(ctx)
	return err
}

func (g telegramRealGateway) Self(ctx context.Context) (*tg.User, error) {
	return g.client.Self(ctx)
}

func (g telegramRealGateway) MessagesGetDialogs(ctx context.Context, req *tg.MessagesGetDialogsRequest) (tg.MessagesDialogsClass, error) {
	return g.client.API().MessagesGetDialogs(ctx, req)
}

func (g telegramRealGateway) MessagesGetHistory(ctx context.Context, req *tg.MessagesGetHistoryRequest) (tg.MessagesMessagesClass, error) {
	return g.client.API().MessagesGetHistory(ctx, req)
}

func (g telegramRealGateway) MessagesSendMessage(ctx context.Context, req *tg.MessagesSendMessageRequest) (tg.UpdatesClass, error) {
	return g.client.API().MessagesSendMessage(ctx, req)
}

func (g telegramRealGateway) ContactsResolveUsername(ctx context.Context, req *tg.ContactsResolveUsernameRequest) (*tg.ContactsResolvedPeer, error) {
	return g.client.API().ContactsResolveUsername(ctx, req)
}

func (g telegramRealGateway) ChannelsJoinChannel(ctx context.Context, req *tg.ChannelsJoinChannelRequest) (tg.MessagesChatInviteJoinResultClass, error) {
	return g.client.API().ChannelsJoinChannel(ctx, req)
}

func (g telegramRealGateway) MessagesImportChatInvite(ctx context.Context, hash string) (tg.MessagesChatInviteJoinResultClass, error) {
	return g.client.API().MessagesImportChatInvite(ctx, hash)
}

// telegramAcquire is the gateway seam: it returns a connected Telegram client
// wrapper, starting the real client if needed.
var telegramAcquire = func(ctx context.Context, apiID int, apiHash string) (telegramGateway, context.Context, error) {
	client, runCtx, err := telegramAcquireClient(ctx, apiID, apiHash)
	if err != nil {
		return nil, nil, err
	}
	return telegramRealGateway{client: client}, runCtx, nil
}

// startRunLocked starts client.Run for the credentials. The caller holds mu.
func (rt *telegramRuntimeState) startRunLocked(apiID int, apiHash string) {
	ctx, cancel := context.WithCancel(context.Background())
	client := telegram.NewClient(apiID, apiHash, telegram.Options{
		SessionStorage: telegramFileStorage{path: telegramSessionPath()},
	})
	connected := make(chan struct{})
	done := make(chan struct{})
	rt.client = client
	rt.ctx = ctx
	rt.cancel = cancel
	rt.connected = connected
	rt.done = done
	rt.runErr = nil
	rt.running = true
	rt.authorized = false

	go func() {
		var once sync.Once
		markConnected := func() { once.Do(func() { close(connected) }) }
		err := client.Run(ctx, func(runCtx context.Context) error {
			st, err := client.Auth().Status(runCtx)
			if err != nil {
				return err
			}
			if !st.Authorized {
				markConnected()
				tbxPost(telegramUINeedsLogin)
				<-runCtx.Done()
				return nil
			}
			opCtx, opCancel := context.WithTimeout(runCtx, 25*time.Second)
			title, username, chats := telegramSessionSummary(opCtx, telegramRealGateway{client: client})
			opCancel()
			rt.mu.Lock()
			rt.authorized = true
			rt.mu.Unlock()
			markConnected()
			tbxPost(func() { telegramUIReady(title, username, chats) })
			<-runCtx.Done()
			return nil
		})
		rt.mu.Lock()
		if rt.client == client {
			rt.running = false
			rt.authorized = false
			rt.client = nil
			rt.cancel = nil
			rt.runErr = err
		}
		rt.mu.Unlock()
		close(done)
		if err != nil && ctx.Err() == nil {
			msg := telegramErrorText(err)
			tbxPost(func() { telegramUIFail(msg) })
		}
	}()
}

// telegramAcquireClient returns the running client, starting it if needed, and
// waits until the client has connected (or failed).
func telegramAcquireClient(ctx context.Context, apiID int, apiHash string) (*telegram.Client, context.Context, error) {
	if apiID <= 0 || strings.TrimSpace(apiHash) == "" {
		return nil, nil, errors.New("Telegram API ID and API hash are not set")
	}
	rt := &telegramRuntime
	rt.mu.Lock()
	if !rt.running {
		rt.startRunLocked(apiID, apiHash)
	}
	client := rt.client
	conn := rt.connected
	done := rt.done
	runCtx := rt.ctx
	rt.mu.Unlock()

	select {
	case <-conn:
		return client, runCtx, nil
	case <-done:
		rt.mu.Lock()
		err := rt.runErr
		rt.mu.Unlock()
		if err == nil {
			err = errors.New("Telegram connection closed")
		}
		return nil, nil, err
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
}

// ── Screen state updates (main loop only) ─────────────────────────────────

func telegramUINeedsLogin() {
	if telegramUI.stage == telegramStageConnecting || telegramUI.stage == "" || telegramUI.stage == telegramStageSetup {
		telegramUI.stage = telegramStageLogin
		telegramUI.busy = false
	} else if telegramUI.stage == telegramStageReady {
		// The saved session ended while the screen was open, or a reconnect
		// found it no longer authorized.
		telegramUI.stage = telegramStageLogin
		telegramUI.busy = false
		telegramUI.chats = nil
		telegramUI.active = telegramChat{}
		telegramUI.inChat = false
		telegramUI.messages = nil
		telegramUINotice("Your Telegram session ended. Sign in again.")
	}
	if _, _, phone := telegramCredentials(appConfig); phone != "" {
		telegramUI.phone = phone
	}
}

func telegramUIReady(title, username string, chats []telegramChat) {
	telegramUI.stage = telegramStageReady
	telegramUI.busy = false
	telegramUI.notice = ""
	telegramUI.title = title
	telegramUI.username = username
	telegramUI.chats = chats
	telegramUI.active = telegramChat{}
	telegramUI.inChat = false
	telegramUI.messages = nil
	telegramUI.nav.scroll = 0
	telegramUI.nav.focus = "join"
}

func telegramUIResetLoggedOut() {
	telegramUI.stage = telegramStageLogin
	telegramUI.busy = false
	telegramUI.notice = "Signed out."
	telegramUI.chats = nil
	telegramUI.active = telegramChat{}
	telegramUI.inChat = false
	telegramUI.messages = nil
	telegramUI.codeHash = ""
	telegramUI.codeHint = ""
	telegramUI.nav.scroll = 0
	telegramUI.nav.focus = "sendcode"
	if _, _, phone := telegramCredentials(appConfig); phone != "" {
		telegramUI.phone = phone
	}
}

func telegramUIFail(msg string) {
	telegramUI.busy = false
	telegramUINotice(msg)
	if telegramUI.stage == telegramStageConnecting || telegramUI.stage == "" {
		if telegramCredsComplete(appConfig) {
			telegramUI.stage = telegramStageLogin
		} else {
			telegramUI.stage = telegramStageSetup
		}
	}
}

func telegramUINotice(msg string) {
	telegramUI.notice = msg
	if strings.TrimSpace(msg) != "" {
		telegramUI.nav.focus = "notice"
		telegramUI.nav.scroll = 0
	}
}

// telegramEnsureStarted is called when the screen opens. A saved session is
// restored in the background; without one the login form is shown at once.
func telegramEnsureStarted(c *Config) {
	if c == nil {
		c = appConfig
	}
	if _, _, phone := telegramCredentials(c); phone != "" {
		telegramUI.phone = phone
	}
	if telegramUI.stage == telegramStageReady {
		return
	}
	if !telegramCredsComplete(c) {
		if telegramUI.stage == "" || telegramUI.stage == telegramStageConnecting {
			telegramUI.stage = telegramStageSetup
		}
		return
	}
	rt := &telegramRuntime
	rt.mu.Lock()
	running := rt.running
	authorized := rt.authorized
	rt.mu.Unlock()
	if running {
		if authorized && telegramUI.stage != telegramStageReady {
			// Should not normally happen; the ready post is next in the queue.
			return
		}
		if telegramUI.stage == "" {
			telegramUI.stage = telegramStageLogin
		}
		return
	}
	if telegramSessionExists() {
		telegramStartConnection(c)
		return
	}
	if telegramUI.stage == "" || telegramUI.stage == telegramStageSetup {
		telegramUI.stage = telegramStageLogin
	}
}

// telegramStartConnection starts the client for saved credentials and waits in
// the background for either a restored session or a request to sign in.
func telegramStartConnection(c *Config) {
	if c == nil {
		c = appConfig
	}
	apiID, apiHash, _ := telegramCredentials(c)
	if apiID <= 0 || apiHash == "" {
		telegramUI.stage = telegramStageSetup
		telegramUINotice("Set your Telegram API ID and API hash first.")
		return
	}
	rt := &telegramRuntime
	rt.mu.Lock()
	already := rt.running
	rt.mu.Unlock()
	if already {
		return
	}
	telegramUI.stage = telegramStageConnecting
	telegramUI.busy = true
	telegramUI.notice = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if _, _, err := telegramAcquireClient(ctx, apiID, apiHash); err != nil {
			msg := telegramErrorText(err)
			tbxPost(func() { telegramUIFail(msg) })
		}
	}()
}

// ── Login flow ────────────────────────────────────────────────────────────

func telegramSendCodeAsync(c *Config) {
	if telegramUI.busy {
		return
	}
	apiID, apiHash, phone := telegramCredentials(c)
	if apiID <= 0 || apiHash == "" {
		telegramUI.stage = telegramStageSetup
		telegramUINotice("Set your Telegram API ID and API hash first.")
		return
	}
	if phone == "" {
		telegramUINotice("Set your phone number first.")
		return
	}
	if !telegramPhoneValid(phone) {
		telegramUINotice("That phone number is not valid. Use the country code, like +1 555 123 4567.")
		return
	}
	telegramUI.busy = true
	telegramUI.notice = ""
	telegramUI.phone = phone
	go func() {
		waitCtx, waitCancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer waitCancel()
		client, runCtx, err := telegramAcquire(waitCtx, apiID, apiHash)
		if err != nil {
			msg := telegramErrorText(err)
			tbxPost(func() { telegramUIFail(msg) })
			return
		}
		opCtx, opCancel := context.WithTimeout(runCtx, 45*time.Second)
		defer opCancel()
		sent, err := client.SendCode(opCtx, phone, auth.SendCodeOptions{})
		if err != nil {
			msg := telegramErrorText(err)
			tbxPost(func() {
				telegramUI.busy = false
				telegramUI.stage = telegramStageLogin
				telegramUINotice(msg)
			})
			return
		}
		switch v := sent.(type) {
		case *tg.AuthSentCode:
			if _, needEmail := v.Type.(*tg.AuthSentCodeTypeSetUpEmailRequired); needEmail {
				tbxPost(func() {
					telegramUI.busy = false
					telegramUI.stage = telegramStageLogin
					telegramUINotice("Telegram wants an email added to your account before a code can be sent here. Add an email in the Telegram app, then try again.")
				})
				return
			}
			if _, firebase := v.Type.(*tg.AuthSentCodeTypeFirebaseSMS); firebase {
				tbxPost(func() {
					telegramUI.busy = false
					telegramUI.stage = telegramStageLogin
					telegramUINotice("Telegram asked for a device check that JukaHub cannot complete. Try again, or sign in with the code sent to your Telegram app.")
				})
				return
			}
			hash := v.PhoneCodeHash
			hint := telegramCodeHint(v.Type)
			tbxPost(func() {
				telegramUI.busy = false
				telegramUI.stage = telegramStageCode
				telegramUI.codeHash = hash
				telegramUI.codeHint = hint
				telegramUI.notice = ""
				telegramUI.nav.scroll = 0
				telegramUI.nav.focus = "code"
			})
		case *tg.AuthSentCodeSuccess:
			title, username, chats := telegramSessionSummary(opCtx, client)
			telegramRuntime.mu.Lock()
			telegramRuntime.authorized = true
			telegramRuntime.mu.Unlock()
			tbxPost(func() { telegramUIReady(title, username, chats) })
		case *tg.AuthSentCodePaymentRequired:
			tbxPost(func() {
				telegramUI.busy = false
				telegramUI.stage = telegramStageLogin
				telegramUINotice("Telegram says this phone number needs Premium to receive the login code here.")
			})
		default:
			tbxPost(func() {
				telegramUI.busy = false
				telegramUI.stage = telegramStageLogin
				telegramUINotice("Telegram did not send a login code. Try again.")
			})
		}
	}()
}

func telegramSubmitCodeAsync(c *Config, code string) {
	if telegramUI.busy {
		return
	}
	apiID, apiHash, phone := telegramCredentials(c)
	if phone == "" {
		phone = telegramUI.phone
	}
	hash := telegramUI.codeHash
	if apiID <= 0 || apiHash == "" {
		telegramUI.stage = telegramStageSetup
		telegramUINotice("Set your Telegram API ID and API hash first.")
		return
	}
	if phone == "" || hash == "" {
		telegramUI.stage = telegramStageLogin
		telegramUINotice("Request a login code first.")
		return
	}
	code = strings.TrimSpace(code)
	if code == "" {
		telegramUINotice("Enter the code Telegram sent you.")
		return
	}
	telegramUI.busy = true
	telegramUI.notice = ""
	go func() {
		waitCtx, waitCancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer waitCancel()
		client, runCtx, err := telegramAcquire(waitCtx, apiID, apiHash)
		if err != nil {
			msg := telegramErrorText(err)
			tbxPost(func() { telegramUIFail(msg) })
			return
		}
		opCtx, opCancel := context.WithTimeout(runCtx, 45*time.Second)
		defer opCancel()
		_, err = client.SignIn(opCtx, phone, code, hash)
		if err != nil {
			if errors.Is(err, auth.ErrPasswordAuthNeeded) || tgerr.Is(err, "SESSION_PASSWORD_NEEDED") {
				tbxPost(func() {
					telegramUI.busy = false
					telegramUI.stage = telegramStagePassword
					telegramUI.notice = ""
					telegramUI.nav.scroll = 0
					telegramUI.nav.focus = "password"
				})
				return
			}
			msg := telegramErrorText(err)
			tbxPost(func() {
				telegramUI.busy = false
				telegramUI.stage = telegramStageCode
				telegramUINotice(msg)
			})
			return
		}
		title, username, chats := telegramSessionSummary(opCtx, client)
		telegramRuntime.mu.Lock()
		telegramRuntime.authorized = true
		telegramRuntime.mu.Unlock()
		tbxPost(func() { telegramUIReady(title, username, chats) })
	}()
}

func telegramSubmitPasswordAsync(c *Config, password string) {
	if telegramUI.busy {
		return
	}
	apiID, apiHash, _ := telegramCredentials(c)
	if apiID <= 0 || apiHash == "" {
		telegramUI.stage = telegramStageSetup
		telegramUINotice("Set your Telegram API ID and API hash first.")
		return
	}
	password = strings.TrimSpace(password)
	if password == "" {
		telegramUINotice("Enter your two-step verification password.")
		return
	}
	telegramUI.busy = true
	telegramUI.notice = ""
	go func() {
		waitCtx, waitCancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer waitCancel()
		client, runCtx, err := telegramAcquire(waitCtx, apiID, apiHash)
		if err != nil {
			msg := telegramErrorText(err)
			tbxPost(func() { telegramUIFail(msg) })
			return
		}
		opCtx, opCancel := context.WithTimeout(runCtx, 45*time.Second)
		defer opCancel()
		_, err = client.Password(opCtx, password)
		if err != nil {
			msg := telegramErrorText(err)
			tbxPost(func() {
				telegramUI.busy = false
				telegramUI.stage = telegramStagePassword
				telegramUINotice(msg)
			})
			return
		}
		title, username, chats := telegramSessionSummary(opCtx, client)
		telegramRuntime.mu.Lock()
		telegramRuntime.authorized = true
		telegramRuntime.mu.Unlock()
		tbxPost(func() { telegramUIReady(title, username, chats) })
	}()
}

func telegramSignOutAsync() {
	if telegramUI.busy {
		return
	}
	telegramUI.busy = true
	telegramUI.notice = ""
	go func() {
		rt := &telegramRuntime
		rt.mu.Lock()
		client := rt.client
		runCtx := rt.ctx
		running := rt.running
		done := rt.done
		cancel := rt.cancel
		rt.mu.Unlock()
		if running && client != nil && runCtx != nil {
			opCtx, opCancel := context.WithTimeout(runCtx, 15*time.Second)
			_, _ = client.LogOut(opCtx)
			opCancel()
		}
		if cancel != nil {
			cancel()
		}
		if running && done != nil {
			select {
			case <-done:
			case <-time.After(6 * time.Second):
			}
		}
		_ = os.Remove(telegramSessionPath())
		rt.mu.Lock()
		if rt.client == client {
			rt.running = false
			rt.authorized = false
			rt.client = nil
			rt.cancel = nil
		}
		rt.mu.Unlock()
		tbxPost(telegramUIResetLoggedOut)
	}()
}

// ── Chats and messages ────────────────────────────────────────────────────

func telegramRefreshChatsAsync(c *Config) {
	if telegramUI.busy {
		return
	}
	apiID, apiHash, _ := telegramCredentials(c)
	if apiID <= 0 || apiHash == "" {
		telegramUI.stage = telegramStageSetup
		telegramUINotice("Set your Telegram API ID and API hash first.")
		return
	}
	telegramUI.busy = true
	telegramUI.notice = ""
	go func() {
		waitCtx, waitCancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer waitCancel()
		client, runCtx, err := telegramAcquire(waitCtx, apiID, apiHash)
		if err != nil {
			msg := telegramErrorText(err)
			tbxPost(func() { telegramUIFail(msg) })
			return
		}
		opCtx, opCancel := context.WithTimeout(runCtx, 35*time.Second)
		defer opCancel()
		chats, err := telegramLoadDialogs(opCtx, client)
		if err != nil {
			msg := telegramErrorText(err)
			tbxPost(func() {
				telegramUI.busy = false
				telegramUINotice(msg)
			})
			return
		}
		tbxPost(func() {
			telegramUI.busy = false
			telegramUI.chats = chats
			if telegramUI.inChat {
				if cur, ok := telegramFindChat(chats, telegramUI.active.Key); ok {
					telegramUI.active = cur
				}
			}
		})
	}()
}

func telegramOpenChatAsync(chat telegramChat) {
	if telegramUI.busy || chat.Peer == nil {
		return
	}
	telegramUI.busy = true
	telegramUI.notice = ""
	apiID, apiHash, _ := telegramCredentials(appConfig)
	if apiID <= 0 || apiHash == "" {
		telegramUI.busy = false
		telegramUINotice("Set your Telegram API ID and API hash first.")
		return
	}
	go func() {
		waitCtx, waitCancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer waitCancel()
		client, runCtx, err := telegramAcquire(waitCtx, apiID, apiHash)
		if err != nil {
			msg := telegramErrorText(err)
			tbxPost(func() { telegramUIFail(msg) })
			return
		}
		opCtx, opCancel := context.WithTimeout(runCtx, 35*time.Second)
		defer opCancel()
		msgs, err := telegramLoadMessages(opCtx, client, chat)
		if err != nil {
			msg := telegramErrorText(err)
			tbxPost(func() {
				telegramUI.busy = false
				telegramUINotice(msg)
			})
			return
		}
		tbxPost(func() {
			telegramUI.busy = false
			telegramUI.active = chat
			telegramUI.inChat = true
			telegramUI.messages = msgs
			telegramUI.nav.scroll = 0
			telegramUI.nav.focus = "send"
		})
	}()
}

func telegramReloadMessagesAsync(chat telegramChat) {
	if telegramUI.busy || chat.Peer == nil {
		return
	}
	apiID, apiHash, _ := telegramCredentials(appConfig)
	if apiID <= 0 || apiHash == "" {
		return
	}
	telegramUI.busy = true
	telegramUI.notice = ""
	go func() {
		waitCtx, waitCancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer waitCancel()
		client, runCtx, err := telegramAcquire(waitCtx, apiID, apiHash)
		if err != nil {
			msg := telegramErrorText(err)
			tbxPost(func() { telegramUIFail(msg) })
			return
		}
		opCtx, opCancel := context.WithTimeout(runCtx, 35*time.Second)
		defer opCancel()
		msgs, err := telegramLoadMessages(opCtx, client, chat)
		if err != nil {
			msg := telegramErrorText(err)
			tbxPost(func() {
				telegramUI.busy = false
				telegramUINotice(msg)
			})
			return
		}
		tbxPost(func() {
			telegramUI.busy = false
			if telegramUI.active.Key == chat.Key {
				telegramUI.messages = msgs
			}
		})
	}()
}

func telegramSendMessageAsync(c *Config, text string) {
	if telegramUI.busy {
		return
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	chat := telegramUI.active
	if chat.Key == "" || chat.Peer == nil {
		telegramUINotice("Open a chat first.")
		return
	}
	apiID, apiHash, _ := telegramCredentials(c)
	if apiID <= 0 || apiHash == "" {
		telegramUI.stage = telegramStageSetup
		telegramUINotice("Set your Telegram API ID and API hash first.")
		return
	}
	telegramUI.busy = true
	telegramUI.notice = ""
	go func() {
		waitCtx, waitCancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer waitCancel()
		client, runCtx, err := telegramAcquire(waitCtx, apiID, apiHash)
		if err != nil {
			msg := telegramErrorText(err)
			tbxPost(func() { telegramUIFail(msg) })
			return
		}
		opCtx, opCancel := context.WithTimeout(runCtx, 35*time.Second)
		defer opCancel()
		_, err = client.MessagesSendMessage(opCtx, &tg.MessagesSendMessageRequest{
			Peer:     chat.Peer,
			Message:  text,
			RandomID: telegramRandomID(),
		})
		if err != nil {
			msg := telegramErrorText(err)
			tbxPost(func() {
				telegramUI.busy = false
				telegramUINotice(msg)
			})
			return
		}
		msgs, herr := telegramLoadMessages(opCtx, client, chat)
		tbxPost(func() {
			telegramUI.busy = false
			if herr == nil && telegramUI.active.Key == chat.Key {
				telegramUI.messages = msgs
				telegramUI.nav.scroll = 1 << 30
			}
		})
	}()
}

func telegramJoinAsync(c *Config, raw string) {
	if telegramUI.busy {
		return
	}
	kind, value, ok := parseTelegramTarget(raw)
	if !ok {
		telegramUINotice("Enter a username like @name or an invite link like t.me/+AbCdEf.")
		return
	}
	apiID, apiHash, _ := telegramCredentials(c)
	if apiID <= 0 || apiHash == "" {
		telegramUI.stage = telegramStageSetup
		telegramUINotice("Set your Telegram API ID and API hash first.")
		return
	}
	telegramUI.busy = true
	telegramUI.notice = ""
	go func() {
		waitCtx, waitCancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer waitCancel()
		client, runCtx, err := telegramAcquire(waitCtx, apiID, apiHash)
		if err != nil {
			msg := telegramErrorText(err)
			tbxPost(func() { telegramUIFail(msg) })
			return
		}
		opCtx, opCancel := context.WithTimeout(runCtx, 45*time.Second)
		defer opCancel()
		chat, msg, err := telegramJoin(opCtx, client, kind, value)
		if err != nil {
			msg := telegramErrorText(err)
			tbxPost(func() {
				telegramUI.busy = false
				telegramUINotice(msg)
			})
			return
		}
		chats, derr := telegramLoadDialogs(opCtx, client)
		if derr != nil {
			chats = nil
		}
		var msgs []telegramMessage
		if chat.Key != "" && chat.Peer != nil {
			msgs, _ = telegramLoadMessages(opCtx, client, chat)
		}
		tbxPost(func() {
			telegramUI.busy = false
			if len(chats) > 0 {
				telegramUI.chats = chats
				if chat.Key != "" {
					if cur, ok := telegramFindChat(chats, chat.Key); ok {
						chat = cur
					}
				}
			} else if chat.Key != "" {
				telegramUI.chats = telegramUpsertChat(telegramUI.chats, chat)
			}
			telegramUI.stage = telegramStageReady
			telegramUINotice(msg)
			if chat.Key != "" {
				telegramUI.active = chat
				telegramUI.inChat = true
				telegramUI.messages = msgs
				telegramUI.nav.scroll = 0
			}
		})
	}()
}

// ── Network helpers ───────────────────────────────────────────────────────

func telegramRandomID() int64 {
	var b [8]byte
	if _, err := rand.Read(b[:]); err == nil {
		v := int64(binary.LittleEndian.Uint64(b[:]) & 0x7fffffffffffffff)
		if v != 0 {
			return v
		}
	}
	return (time.Now().UnixNano() & 0x7fffffffffffffff) | 1
}

func telegramCodeHint(t tg.AuthSentCodeTypeClass) string {
	switch v := t.(type) {
	case *tg.AuthSentCodeTypeApp:
		if v.Length > 0 {
			return fmt.Sprintf("Telegram sent a %d-digit code to your Telegram app.", v.Length)
		}
		return "Telegram sent the code to your Telegram app."
	case *tg.AuthSentCodeTypeSMS:
		if v.Length > 0 {
			return fmt.Sprintf("Telegram sent a %d-digit code by SMS.", v.Length)
		}
		return "Telegram sent the code by SMS."
	case *tg.AuthSentCodeTypeEmailCode:
		return "Telegram sent a login code to your email."
	case *tg.AuthSentCodeTypeCall:
		return "Telegram will call you with the login code."
	case *tg.AuthSentCodeTypeFlashCall:
		return "Telegram will call you. The last digits of the number are the code."
	case *tg.AuthSentCodeTypeMissedCall:
		return "Telegram will call you. The missed call number shows the code."
	case *tg.AuthSentCodeTypeFragmentSMS:
		return "Telegram sent a login code by SMS."
	default:
		return "Telegram sent a login code to your phone."
	}
}

func telegramSessionSummary(ctx context.Context, client telegramGateway) (title, username string, chats []telegramChat) {
	title = "Telegram"
	if self, err := client.Self(ctx); err == nil && self != nil {
		title = telegramUserTitle(self)
		username = self.Username
	}
	chats, _ = telegramLoadDialogs(ctx, client)
	return title, username, chats
}

func telegramLoadDialogs(ctx context.Context, api telegramGateway) ([]telegramChat, error) {
	res, err := api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
		OffsetPeer: &tg.InputPeerEmpty{},
		Limit:      50,
	})
	if err != nil {
		return nil, err
	}
	var dialogs []tg.DialogClass
	var chatsRaw []tg.ChatClass
	var usersRaw []tg.UserClass
	switch v := res.(type) {
	case *tg.MessagesDialogs:
		dialogs, chatsRaw, usersRaw = v.Dialogs, v.Chats, v.Users
	case *tg.MessagesDialogsSlice:
		dialogs, chatsRaw, usersRaw = v.Dialogs, v.Chats, v.Users
	default:
		return nil, nil
	}
	users := map[int64]*tg.User{}
	chats := map[int64]*tg.Chat{}
	channels := map[int64]*tg.Channel{}
	for _, u := range usersRaw {
		if uu, ok := u.(*tg.User); ok {
			users[uu.ID] = uu
		}
	}
	for _, c := range chatsRaw {
		switch cc := c.(type) {
		case *tg.Chat:
			chats[cc.ID] = cc
		case *tg.Channel:
			channels[cc.ID] = cc
		}
	}
	out := make([]telegramChat, 0, len(dialogs))
	for _, d := range dialogs {
		dialog, ok := d.(*tg.Dialog)
		if !ok {
			continue
		}
		var chat telegramChat
		chat.Unread = dialog.UnreadCount
		switch p := dialog.Peer.(type) {
		case *tg.PeerUser:
			u := users[p.UserID]
			if u == nil {
				continue
			}
			chat = telegramChatFromUser(u, chat.Unread)
		case *tg.PeerChat:
			c := chats[p.ChatID]
			if c == nil {
				continue
			}
			chat = telegramChatFromGroup(c, chat.Unread)
		case *tg.PeerChannel:
			c := channels[p.ChannelID]
			if c == nil {
				continue
			}
			chat = telegramChatFromChannel(c, chat.Unread)
		}
		if chat.Key != "" {
			out = append(out, chat)
		}
	}
	return out, nil
}

func telegramUserTitle(u *tg.User) string {
	if u == nil {
		return "Telegram user"
	}
	name := strings.TrimSpace(strings.TrimSpace(u.FirstName + " " + u.LastName))
	if name != "" {
		return name
	}
	if u.Username != "" {
		return "@" + u.Username
	}
	return "User " + strconv.FormatInt(u.ID, 10)
}

func telegramChatFromUser(u *tg.User, unread int) telegramChat {
	sub := "Direct message"
	if u.Username != "" {
		sub = "@" + u.Username
	}
	return telegramChat{
		Key:    "user:" + strconv.FormatInt(u.ID, 10),
		Title:  telegramUserTitle(u),
		Sub:    sub,
		Kind:   "user",
		Unread: unread,
		Peer:   &tg.InputPeerUser{UserID: u.ID, AccessHash: u.AccessHash},
	}
}

func telegramChatFromGroup(c *tg.Chat, unread int) telegramChat {
	return telegramChat{
		Key:    "chat:" + strconv.FormatInt(c.ID, 10),
		Title:  c.Title,
		Sub:    "Group",
		Kind:   "group",
		Unread: unread,
		Peer:   &tg.InputPeerChat{ChatID: c.ID},
	}
}

func telegramChatFromChannel(c *tg.Channel, unread int) telegramChat {
	sub := "Channel"
	if c.Megagroup {
		sub = "Group"
	}
	if c.Username != "" {
		sub = "@" + c.Username
	}
	return telegramChat{
		Key:    "channel:" + strconv.FormatInt(c.ID, 10),
		Title:  c.Title,
		Sub:    sub,
		Kind:   "channel",
		Unread: unread,
		Peer:   &tg.InputPeerChannel{ChannelID: c.ID, AccessHash: c.AccessHash},
	}
}

func telegramHistoryParts(res tg.MessagesMessagesClass) (msgs []tg.MessageClass, users []tg.UserClass, chats []tg.ChatClass) {
	switch v := res.(type) {
	case *tg.MessagesMessages:
		return v.Messages, v.Users, v.Chats
	case *tg.MessagesMessagesSlice:
		return v.Messages, v.Users, v.Chats
	case *tg.MessagesChannelMessages:
		return v.Messages, v.Users, v.Chats
	}
	return nil, nil, nil
}

func telegramLoadMessages(ctx context.Context, api telegramGateway, chat telegramChat) ([]telegramMessage, error) {
	if chat.Peer == nil {
		return nil, errors.New("no chat selected")
	}
	res, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{
		Peer:  chat.Peer,
		Limit: 30,
	})
	if err != nil {
		return nil, err
	}
	raw, usersRaw, chatsRaw := telegramHistoryParts(res)
	users := map[int64]*tg.User{}
	chats := map[int64]*tg.Chat{}
	channels := map[int64]*tg.Channel{}
	for _, u := range usersRaw {
		if uu, ok := u.(*tg.User); ok {
			users[uu.ID] = uu
		}
	}
	for _, c := range chatsRaw {
		switch cc := c.(type) {
		case *tg.Chat:
			chats[cc.ID] = cc
		case *tg.Channel:
			channels[cc.ID] = cc
		}
	}
	out := make([]telegramMessage, 0, len(raw))
	for _, mc := range raw {
		m, ok := mc.(*tg.Message)
		if !ok {
			continue
		}
		text := strings.TrimSpace(m.Message)
		if text == "" {
			text = "[Media or service message]"
		}
		sender := chat.Title
		if sender == "" {
			sender = "Telegram"
		}
		if m.Out {
			sender = "You"
		} else {
			switch p := m.FromID.(type) {
			case *tg.PeerUser:
				if u := users[p.UserID]; u != nil {
					sender = telegramUserTitle(u)
				}
			case *tg.PeerChat:
				if c := chats[p.ChatID]; c != nil {
					sender = c.Title
				}
			case *tg.PeerChannel:
				if c := channels[p.ChannelID]; c != nil {
					sender = c.Title
				}
			}
		}
		out = append(out, telegramMessage{Sender: sender, Text: text, Out: m.Out, Date: m.Date})
	}
	// getHistory returns the newest message first; the screen reads top to
	// bottom, oldest to newest.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// telegramJoin resolves a username or imports an invite, joining a channel or
// supergroup (or opening a user's direct chat). chat.Key is empty when the join
// only sent a request or needs the Telegram app; msg then says what happened.
func telegramJoin(ctx context.Context, api telegramGateway, kind, value string) (telegramChat, string, error) {
	if kind == "invite" {
		res, err := api.MessagesImportChatInvite(ctx, value)
		if err != nil {
			if tgerr.Is(err, "USER_ALREADY_PARTICIPANT") {
				return telegramChat{}, "You are already in that chat.", nil
			}
			if tgerr.Is(err, "INVITE_REQUEST_SENT") {
				return telegramChat{}, "Join request sent. An admin must approve you.", nil
			}
			return telegramChat{}, "", err
		}
		if _, ok := res.(*tg.MessagesChatInviteJoinResultWebView); ok {
			return telegramChat{}, "This invite needs the Telegram app to finish joining.", nil
		}
		if chat, ok := telegramChatFromUpdates(res); ok {
			return chat, "Joined " + chat.Title, nil
		}
		return telegramChat{}, "Joined. The chat is in your chat list.", nil
	}

	res, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: value})
	if err != nil {
		return telegramChat{}, "", err
	}
	switch p := res.Peer.(type) {
	case *tg.PeerUser:
		var user *tg.User
		for _, u := range res.Users {
			if uu, ok := u.(*tg.User); ok && uu.ID == p.UserID {
				user = uu
				break
			}
		}
		if user == nil {
			return telegramChat{}, "", errors.New("Telegram found no user with that username")
		}
		chat := telegramChatFromUser(user, 0)
		return chat, "Opened chat with " + chat.Title, nil
	case *tg.PeerChat:
		for _, c := range res.Chats {
			if cg, ok := c.(*tg.Chat); ok && cg.ID == p.ChatID {
				chat := telegramChatFromGroup(cg, 0)
				return chat, "Opened " + chat.Title, nil
			}
		}
		return telegramChat{}, "", errors.New("Telegram found no group with that username")
	case *tg.PeerChannel:
		var channel *tg.Channel
		for _, c := range res.Chats {
			if ch, ok := c.(*tg.Channel); ok && ch.ID == p.ChannelID {
				channel = ch
				break
			}
		}
		if channel == nil {
			return telegramChat{}, "", errors.New("Telegram found no channel with that username")
		}
		chat := telegramChatFromChannel(channel, 0)
		joined, err := api.ChannelsJoinChannel(ctx, &tg.ChannelsJoinChannelRequest{
			Channel: &tg.InputChannel{ChannelID: channel.ID, AccessHash: channel.AccessHash},
		})
		if err != nil {
			if tgerr.Is(err, "USER_ALREADY_PARTICIPANT") {
				return chat, "Opened " + chat.Title, nil
			}
			if tgerr.Is(err, "INVITE_REQUEST_SENT") {
				return telegramChat{}, "Join request sent. An admin must approve you.", nil
			}
			return telegramChat{}, "", err
		}
		if _, ok := joined.(*tg.MessagesChatInviteJoinResultWebView); ok {
			return telegramChat{}, "This chat needs the Telegram app to finish joining.", nil
		}
		return chat, "Joined " + chat.Title, nil
	default:
		return telegramChat{}, "", errors.New("Telegram found no user or chat with that username")
	}
}

func telegramChatFromUpdates(res tg.MessagesChatInviteJoinResultClass) (telegramChat, bool) {
	ok, is := res.(*tg.MessagesChatInviteJoinResultOk)
	if !is || ok.Updates == nil {
		return telegramChat{}, false
	}
	var chats []tg.ChatClass
	var users []tg.UserClass
	switch u := ok.Updates.(type) {
	case *tg.Updates:
		chats, users = u.Chats, u.Users
	case *tg.UpdatesCombined:
		chats, users = u.Chats, u.Users
	default:
		return telegramChat{}, false
	}
	for _, c := range chats {
		switch cc := c.(type) {
		case *tg.Chat:
			return telegramChatFromGroup(cc, 0), true
		case *tg.Channel:
			return telegramChatFromChannel(cc, 0), true
		}
	}
	_ = users
	return telegramChat{}, false
}

func telegramFindChat(chats []telegramChat, key string) (telegramChat, bool) {
	for _, c := range chats {
		if c.Key == key {
			return c, true
		}
	}
	return telegramChat{}, false
}

func telegramUpsertChat(chats []telegramChat, chat telegramChat) []telegramChat {
	for i := range chats {
		if chats[i].Key == chat.Key {
			chats[i] = chat
			return chats
		}
	}
	return append([]telegramChat{chat}, chats...)
}

// ── Invite links and usernames ────────────────────────────────────────────

// parseTelegramTarget turns what the user typed into a username or an invite
// hash. It accepts "@name", "name", "t.me/name", "https://t.me/name",
// "t.me/+hash", "t.me/joinchat/hash", tg://resolve?domain=name and
// tg://join?invite=hash.
func parseTelegramTarget(raw string) (kind, value string, ok bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", false
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "tg://") {
		q := s[5:]
		if i := strings.IndexByte(q, '?'); i >= 0 {
			q = q[i+1:]
		}
		vals := map[string]string{}
		for _, part := range strings.Split(q, "&") {
			if kv := strings.SplitN(part, "=", 2); len(kv) == 2 {
				vals[strings.ToLower(kv[0])] = kv[1]
			}
		}
		if dom, ok := vals["domain"]; ok {
			return telegramUsernameTarget(dom)
		}
		if inv, ok := vals["invite"]; ok {
			return telegramInviteTarget(inv)
		}
		return "", "", false
	}
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	for _, prefix := range []string{"https://", "http://", "www."} {
		if strings.HasPrefix(lower, prefix) {
			s = s[len(prefix):]
			lower = strings.ToLower(s)
		}
	}
	for _, host := range []string{"t.me/", "telegram.me/", "telegram.dog/", "tele.me/"} {
		if strings.HasPrefix(lower, host) {
			rest := s[len(host):]
			rest = strings.Trim(rest, "/")
			if rest == "" {
				return "", "", false
			}
			if strings.HasPrefix(strings.ToLower(rest), "s/") {
				rest = rest[2:]
			}
			if strings.HasPrefix(rest, "+") {
				return telegramInviteTarget(rest[1:])
			}
			if strings.HasPrefix(strings.ToLower(rest), "joinchat/") {
				return telegramInviteTarget(rest[len("joinchat/"):])
			}
			if slash := strings.IndexByte(rest, '/'); slash >= 0 {
				rest = rest[:slash]
			}
			return telegramUsernameTarget(rest)
		}
	}
	s = strings.TrimPrefix(s, "@")
	if strings.HasPrefix(s, "+") {
		return telegramInviteTarget(s[1:])
	}
	if strings.HasPrefix(strings.ToLower(s), "joinchat/") {
		return telegramInviteTarget(s[len("joinchat/"):])
	}
	return telegramUsernameTarget(s)
}

func telegramUsernameTarget(s string) (string, string, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "@")
	s = strings.Trim(s, "/")
	if len(s) < 3 || len(s) > 32 {
		return "", "", false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_') {
			return "", "", false
		}
	}
	return "username", strings.ToLower(s), true
}

func telegramInviteTarget(s string) (string, string, bool) {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "/")
	if len(s) < 6 || len(s) > 64 {
		return "", "", false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return "", "", false
		}
	}
	return "invite", s, true
}

// ── Error text ────────────────────────────────────────────────────────────

func telegramErrorText(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "Telegram took too long to answer. Check your internet and try again."
	}
	var signUp *auth.SignUpRequired
	if errors.As(err, &signUp) {
		return "This phone number has no Telegram account. Create one in the Telegram app first."
	}
	if errors.Is(err, auth.ErrPasswordInvalid) {
		return "Wrong password. Try again."
	}
	text := strings.ToUpper(err.Error())
	has := func(s string) bool { return strings.Contains(text, s) }
	switch {
	case tgerr.Is(err, "PHONE_CODE_INVALID", "PHONE_CODE_EMPTY", "PHONE_CODE_EXPIRED") || has("PHONE_CODE_INVALID") || has("PHONE_CODE_EXPIRED") || has("PHONE_CODE_EMPTY"):
		return "That code is not valid or has expired. Check it and try again."
	case has("PASSWORD_HASH_INVALID") || has("INVALID PASSWORD"):
		return "Wrong password. Try again."
	case has("SESSION_PASSWORD_NEEDED"):
		return "Enter your two-step verification password."
	case has("PHONE_NUMBER_INVALID"):
		return "That phone number is not valid. Use the country code, like +1 555 123 4567."
	case has("PHONE_NUMBER_BANNED"):
		return "Telegram blocked this phone number."
	case has("PHONE_NUMBER_FLOOD"):
		return "Too many accounts use this number. Try again later."
	case has("API_ID_INVALID") || has("API_ID_PUBLISHED_FLOOD") || has("API_ID_PERMISSION_EMPTY"):
		return "Telegram rejected the API ID or API hash. Check them at my.telegram.org."
	case has("USERNAME_NOT_OCCUPIED") || has("USERNAME_INVALID") || has("TARGET_USERNAME_INVALID") || has("USERNAME_PURCHASE_AVAILABLE"):
		return "No Telegram user or chat has that username."
	case has("INVITE_HASH_EXPIRED") || has("INVITE_HASH_INVALID"):
		return "This invite link is invalid or expired."
	case has("CHANNEL_PRIVATE"):
		return "That chat is private. Use its invite link."
	case has("CHANNELS_TOO_MUCH"):
		return "You have joined too many channels and groups."
	case has("CHAT_WRITE_FORBIDDEN") || has("CHAT_SEND_PLAIN_FORBIDDEN") || has("CHAT_ADMIN_REQUIRED") || has("CHAT_SEND_MEDIA_FORBIDDEN") || has("USER_BANNED_IN_CHANNEL"):
		return "You cannot send messages in this chat."
	case has("AUTH_KEY_UNREGISTERED") || has("SESSION_EXPIRED") || has("USER_DEACTIVATED"):
		return "Your Telegram session is no longer valid. Sign in again."
	case has("FLOOD_WAIT") || has("FLOOD_PREMIUM_WAIT"):
		return "Telegram asked you to wait a little before trying again."
	}
	if msg := strings.TrimSpace(plainNetworkError(err)); msg != "" {
		return msg
	}
	if msg := strings.TrimSpace(err.Error()); msg != "" {
		return msg
	}
	return "Telegram could not finish that. Try again."
}

// telegramUserFromResolved finds a user in a resolved peer result.
func telegramUserFromResolved(res *tg.ContactsResolvedPeer, id int64) *tg.User {
	if res == nil {
		return nil
	}
	for _, u := range res.Users {
		if uu, ok := u.(*tg.User); ok && uu.ID == id {
			return uu
		}
	}
	return nil
}
