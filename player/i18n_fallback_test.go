package main

import "testing"

// TestUICatalogueMissingKeyFallsBack: a catalogue that does not know a string
// draws the English one, never an empty label and never a broken pattern. The
// UI is written in English, so the key is the fallback value.
func TestUICatalogueMissingKeyFallsBack(t *testing.T) {
	cat, err := uiParseCatalog("es", []byte(`{
		"language": "es", "name": "Español",
		"strings": {
			"Settings": "Ajustes",
			"%d games": "%d juegos",
			"Deleted %d files": "Se borraron %d archivos",
			"Empty": "",
			"Bad placeholders": "%s and %s"
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ english, want string }{
		{"Settings", "Ajustes"},
		{"12 games", "12 juegos"},
		{"Deleted 3 files", "Se borraron 3 archivos"}, // the pattern
		{"Settings: On", "Ajustes: On"},               // a known label, a value that is no key
		{"Empty", "Empty"},                            // an empty value is dropped at parse time
		{"Bad placeholders", "Bad placeholders"},      // it does not match its key
		{"Not in the catalogue", "Not in the catalogue"},
		{"", ""},
	} {
		if got := cat.translatePlain(tc.english); got != tc.want {
			t.Fatalf("%q = %q, want %q", tc.english, got, tc.want)
		}
	}
	// The English fast path is no catalogue: the string itself.
	prev := uiActive.Load()
	uiActive.Store(nil)
	defer uiActive.Store(prev)
	if got := uiT("Settings"); got != "Settings" {
		t.Fatalf("uiT with no catalogue = %q", got)
	}
}

// A plugin error reads translated to its last sentence: the title, the plugin's
// own layer and the reason are each a catalogue entry, so a Russian screen says
// what failed instead of an English paragraph inside it (2026-12-04: a Save
// guard backup error drew in English over a Russian interface).
// The SSH failure the Smart Pro drew in English on a Russian screen
// (2026-12-12: "SSH failed: start SSH server on ... address already in use"):
// every shipped catalogue translates the wrapper, the server start and the
// bind reason, and the Errors tab. The patterns nest, so the row reads as one
// sentence in the interface language instead of an English paragraph.
func TestNotificationErrorTranslatesInEveryLanguage(t *testing.T) {
	const msg = "SSH failed: start SSH server on 0.0.0.0:2222: listen tcp 0.0.0.0:2222: bind: address already in use"
	want := map[string]string{
		"de":    "SSH fehlgeschlagen: SSH-Server auf 0.0.0.0:2222 starten: TCP 0.0.0.0:2222 abhören: Bindung: Adresse wird bereits verwendet",
		"es":    "Error de SSH: iniciar el servidor SSH en 0.0.0.0:2222: escuchar TCP 0.0.0.0:2222: enlazar: la dirección ya está en uso",
		"fr":    "Échec de SSH : démarrer le serveur SSH sur 0.0.0.0:2222 : écouter TCP 0.0.0.0:2222 : liaison : adresse déjà utilisée",
		"it":    "SSH non riuscito: avviare il server SSH su 0.0.0.0:2222: ascolto TCP 0.0.0.0:2222: associazione: indirizzo già in uso",
		"ja":    "SSH に失敗しました: 0.0.0.0:2222 で SSH サーバーを開始できません: TCP 0.0.0.0:2222 を待ち受け: バインド: アドレスは既に使用中です",
		"ko":    "SSH 실패: 0.0.0.0:2222에서 SSH 서버를 시작할 수 없습니다: TCP 0.0.0.0:2222 수신: 바인딩: 주소가 이미 사용 중입니다",
		"pt-BR": "Falha no SSH: iniciar o servidor SSH em 0.0.0.0:2222: escutar TCP 0.0.0.0:2222: vincular: endereço já está em uso",
		"ru":    "Ошибка SSH: не удалось запустить SSH-сервер на 0.0.0.0:2222: прослушивание TCP 0.0.0.0:2222: привязка: адрес уже используется",
		"uk":    "Помилка SSH: не вдалося запустити SSH-сервер на 0.0.0.0:2222: прослуховування TCP 0.0.0.0:2222: прив'язка: адреса вже використовується",
		"zh-CN": "SSH 失败：在 0.0.0.0:2222 上启动 SSH 服务器失败：监听 TCP 0.0.0.0:2222：绑定：地址已在使用中",
	}
	errors := map[string]string{
		"de": "Fehler", "es": "Errores", "fr": "Erreurs", "it": "Errori",
		"ja": "エラー", "ko": "오류", "pt-BR": "Erros", "ru": "Ошибки",
		"uk": "Помилки", "zh-CN": "错误",
	}
	prev := uiActive.Load()
	defer uiActive.Store(prev)
	for code, wantMsg := range want {
		cat, err := uiLoadCatalog(code)
		if err != nil {
			t.Fatalf("%s: %v", code, err)
		}
		if got := cat.translatePlain("Errors"); got != errors[code] {
			t.Errorf("%s: Errors = %q, want %q", code, got, errors[code])
		}
		if got := cat.translatePlain(msg); got != wantMsg {
			t.Errorf("%s: SSH error = %q, want %q", code, got, wantMsg)
		}
		// The fold count is added after the translation, so the patterns still
		// see "address already in use" at the end.
		uiActive.Store(cat)
		if got := notifRowMessage(notification{Message: msg, Repeat: 4}); got != wantMsg+"  x4" {
			t.Errorf("%s: repeated row = %q, want %q", code, got, wantMsg+"  x4")
		}
	}
}

func TestUIComposedPluginErrorTranslates(t *testing.T) {
	cat, err := uiParseCatalog("ru", []byte(`{
		"language": "ru", "name": "Русский",
		"strings": {
			"Save guard": "Страж сохранений",
			"Plugin error: %s": "Ошибка плагина: %s",
			"backup failed: %s": "не удалось создать резервную копию: %s",
			"save folders exceed the %s snapshot limit": "папки сохранений превышают лимит снимка (%s)"
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	// The shipped Russian catalogue carries the same entries, so the real
	// notification reads translated and not only this test's copy.
	if ru, err := uiLoadCatalog("ru"); err != nil {
		t.Fatalf("the shipped Russian catalogue: %v", err)
	} else if got, want := ru.translatePlain("Save guard: Plugin error: backup failed: save folders exceed the 1.0 GB snapshot limit"), "Страж сохранений: Ошибка плагина: не удалось создать резервную копию: папки сохранений превышают лимит снимка (1.0 GB)"; got != want {
		t.Fatalf("the shipped catalogue drew %q, want %q", got, want)
	}
	for _, tc := range []struct{ english, want string }{
		{
			"save folders exceed the 1.0 GB snapshot limit",
			"папки сохранений превышают лимит снимка (1.0 GB)",
		},
		{
			"Plugin error: backup failed: save folders exceed the 1.0 GB snapshot limit",
			"Ошибка плагина: не удалось создать резервную копию: папки сохранений превышают лимит снимка (1.0 GB)",
		},
		{
			"Save guard: Plugin error: backup failed: save folders exceed the 1.0 GB snapshot limit",
			"Страж сохранений: Ошибка плагина: не удалось создать резервную копию: папки сохранений превышают лимит снимка (1.0 GB)",
		},
		// A name or a number in a message is not translated.
		{"Plugin error: the port is no longer installed: Futurama.sh", "Ошибка плагина: the port is no longer installed: Futurama.sh"},
	} {
		if got := cat.translatePlain(tc.english); got != tc.want {
			t.Fatalf("%q = %q, want %q", tc.english, got, tc.want)
		}
	}
}
