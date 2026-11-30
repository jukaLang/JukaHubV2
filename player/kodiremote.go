package main

// kodiremote.go — drive a Kodi box on the home network over its JSON-RPC HTTP
// interface. The endpoint, commands and reply parsing are pure; the transport
// is a short, bounded HTTP POST with optional Basic auth from the environment
// (never from the command line, where it would land in shell history). No
// display or Kodi installation is needed to test it.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const kodiMaxReply = 1 << 20

// kodiEndpoint accepts a host, a host with a port, or a full /jsonrpc URL and
// always returns the JSON-RPC endpoint. A missing scheme means http, which is
// what a box on the home network serves.
func kodiEndpoint(base string) (string, error) {
	base = strings.TrimSpace(base)
	if base == "" {
		return "", errors.New("no Kodi address given")
	}
	if !strings.Contains(base, "://") {
		base = "http://" + base
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("bad Kodi address %q", base)
	}
	u.Path = strings.TrimSuffix(u.Path, "/")
	if !strings.HasSuffix(u.Path, "/jsonrpc") {
		u.Path += "/jsonrpc"
	}
	u.RawQuery, u.Fragment = "", ""
	return u.String(), nil
}

// kodiRequest builds one JSON-RPC 2.0 command. Params are always an object so
// a missing argument is an empty object rather than null.
func kodiRequest(id int, method string, params map[string]interface{}) []byte {
	if params == nil {
		params = map[string]interface{}{}
	}
	b, _ := json.Marshal(struct {
		Version string                 `json:"jsonrpc"`
		ID      int                    `json:"id"`
		Method  string                 `json:"method"`
		Params  map[string]interface{} `json:"params"`
	}{Version: "2.0", ID: id, Method: method, Params: params})
	return b
}

type kodiRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *kodiRPCError) Error() string {
	return fmt.Sprintf("Kodi error %d: %s", e.Code, e.Message)
}

// kodiDecodeReply reads one JSON-RPC reply, surfacing Kodi's own error object
// before the result. A reply to a different id is refused so a pipelined
// response cannot be mistaken for this command's.
func kodiDecodeReply(data []byte, wantID int) (json.RawMessage, error) {
	var reply struct {
		Result json.RawMessage `json:"result"`
		Error  *kodiRPCError   `json:"error"`
		ID     int             `json:"id"`
	}
	if err := json.Unmarshal(data, &reply); err != nil {
		return nil, fmt.Errorf("bad Kodi reply: %w", err)
	}
	if reply.Error != nil {
		return nil, reply.Error
	}
	if reply.ID != wantID {
		return nil, fmt.Errorf("Kodi replied to id %d, wanted %d", reply.ID, wantID)
	}
	if len(reply.Result) == 0 {
		return nil, errors.New("Kodi reply has no result")
	}
	return reply.Result, nil
}

// kodiCall performs one command. The context lets a caller give up on a box
// that has gone to sleep without waiting for the HTTP client's full timeout.
func kodiCall(ctx context.Context, client *http.Client, endpoint, user, pass, method string, params map[string]interface{}) (json.RawMessage, error) {
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	body := kodiRequest(1, method, params)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if user != "" {
		req.SetBasicAuth(user, pass)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("Kodi replied with HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, kodiMaxReply+1))
	if err != nil {
		return nil, err
	}
	if len(data) > kodiMaxReply {
		return nil, errors.New("Kodi reply is too large")
	}
	return kodiDecodeReply(data, 1)
}

// kodiNowPlaying reads the current item's title from whichever player is
// active. Kodi labels both music and video players "playerid".
func kodiNowPlaying(ctx context.Context, client *http.Client, endpoint, user, pass string) (string, error) {
	players, err := kodiCall(ctx, client, endpoint, user, pass, "Player.GetActivePlayers", nil)
	if err != nil {
		return "", err
	}
	var active []struct {
		PlayerID int `json:"playerid"`
	}
	if err := json.Unmarshal(players, &active); err != nil {
		return "", err
	}
	if len(active) == 0 {
		return "", nil
	}
	item, err := kodiCall(ctx, client, endpoint, user, pass, "Player.GetItem", map[string]interface{}{
		"playerid":   active[0].PlayerID,
		"properties": []string{"title", "artist"},
	})
	if err != nil {
		return "", err
	}
	var result struct {
		Item struct {
			Title  string   `json:"title"`
			Label  string   `json:"label"`
			Artist []string `json:"artist"`
		} `json:"item"`
	}
	if err := json.Unmarshal(item, &result); err != nil {
		return "", err
	}
	label := strings.TrimSpace(result.Item.Title)
	if label == "" {
		label = strings.TrimSpace(result.Item.Label)
	}
	if len(result.Item.Artist) > 0 {
		label += " — " + strings.Join(result.Item.Artist, ", ")
	}
	return label, nil
}

// kodiCommand maps a short CLI verb to a JSON-RPC method and params. Unknown
// verbs are refused here, before any network call.
func kodiCommand(verb, arg string) (string, map[string]interface{}, error) {
	switch strings.ToLower(strings.TrimSpace(verb)) {
	case "ping":
		return "JSONRPC.Ping", nil, nil
	case "status":
		return "Player.GetActivePlayers", nil, nil
	case "play":
		return "Player.PlayPause", map[string]interface{}{"playerid": 0, "play": true}, nil
	case "pause":
		return "Player.PlayPause", map[string]interface{}{"playerid": 0, "play": false}, nil
	case "stop":
		return "Player.Stop", map[string]interface{}{"playerid": 0}, nil
	case "next":
		return "Player.GoTo", map[string]interface{}{"playerid": 0, "to": "next"}, nil
	case "previous":
		return "Player.GoTo", map[string]interface{}{"playerid": 0, "to": "previous"}, nil
	case "volume", "seek":
		value, err := strconv.Atoi(strings.TrimSpace(arg))
		if err != nil {
			return "", nil, fmt.Errorf("%s needs a number, got %q", verb, arg)
		}
		if verb == "volume" {
			if value < 0 || value > 100 {
				return "", nil, errors.New("volume must be 0..100")
			}
			return "Application.SetVolume", map[string]interface{}{"volume": value}, nil
		}
		if value < 0 {
			return "", nil, errors.New("seek must not be negative")
		}
		return "Player.Seek", map[string]interface{}{"playerid": 0, "value": map[string]interface{}{"seconds": value}}, nil
	default:
		return "", nil, fmt.Errorf("unknown Kodi command %q", verb)
	}
}

// handleKodiCommand handles `JukaHub --kodi <host> <command> [arg]`. Credentials
// come from KODI_USER and KODI_PASS when set.
func handleKodiCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--kodi" {
		return false, 0
	}
	if len(args) < 3 || len(args) > 4 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --kodi <host[:port]> <ping|status|now|play|pause|stop|next|previous|volume|seek> [arg]")
		return true, 2
	}
	endpoint, err := kodiEndpoint(args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: Kodi:", err)
		return true, 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if strings.EqualFold(args[2], "now") {
		label, err := kodiNowPlaying(ctx, nil, endpoint, os.Getenv("KODI_USER"), os.Getenv("KODI_PASS"))
		if err != nil {
			fmt.Fprintln(os.Stderr, "JukaHub: Kodi:", err)
			return true, 1
		}
		if label == "" {
			fmt.Println("nothing playing")
		} else {
			fmt.Println(label)
		}
		return true, 0
	}
	arg := ""
	if len(args) == 4 {
		arg = args[3]
	}
	method, params, err := kodiCommand(args[2], arg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: Kodi:", err)
		return true, 1
	}
	result, err := kodiCall(ctx, nil, endpoint, os.Getenv("KODI_USER"), os.Getenv("KODI_PASS"), method, params)
	if err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: Kodi:", err)
		return true, 1
	}
	fmt.Println(string(result))
	return true, 0
}
