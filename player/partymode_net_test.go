package main

import (
	"encoding/json"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A whole round of Guess the Game over the real handler: two phones join,
// one buzzes, misses, the other takes the point.
func TestPartyModePhonesPlayARound(t *testing.T) {
	room := newPmodeRoom()
	srv := newPmodeServer(room)
	web := httptest.NewServer(srv.handler())
	defer web.Close()
	defer srv.Stop()

	deck := []pmodeCard{{Title: "A", Art: "a"}, {Title: "B", Art: "b"}, {Title: "C", Art: "c"}, {Title: "D", Art: "d"}, {Title: "E", Art: "e"}}
	room.SetDeck(deck)

	post := func(path, body string) (int, map[string]interface{}) {
		t.Helper()
		res, err := http.Post(web.URL+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]interface{}
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	join := func(name string) string {
		t.Helper()
		code, out := post("/api/pm/join", `{"room":"`+strings.ToLower(room.Code())+`","name":"`+name+`"}`)
		if code != http.StatusOK {
			t.Fatalf("join %s: %d %v", name, code, out)
		}
		return out["token"].(string)
	}
	state := func(token string, v uint64) pmodeStateJSON {
		t.Helper()
		res, err := http.Get(web.URL + "/api/pm/state?t=" + token + "&v=" + strconv.FormatUint(v, 10))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("state: %d", res.StatusCode)
		}
		var s pmodeStateJSON
		if err := json.NewDecoder(res.Body).Decode(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	if code, _ := post("/api/pm/join", `{"room":"nope","name":"x"}`); code != http.StatusForbidden {
		t.Fatalf("wrong code: %d", code)
	}
	ann, bob := join("Ann"), join("Ann")
	lobby := state(ann, 0)
	if lobby.Phase != "lobby" || len(lobby.Players) != 2 || lobby.Players[0].Name == lobby.Players[1].Name {
		t.Fatalf("lobby: %+v", lobby)
	}

	// A waiting poll ends as soon as the room changes.
	got := make(chan pmodeStateJSON, 1)
	go func() { got <- state(bob, state(bob, 0).V) }()
	time.Sleep(100 * time.Millisecond)
	if err := room.Start(time.Now()); err != nil {
		t.Fatal(err)
	}
	select {
	case s := <-got:
		if s.Phase != "intro" {
			t.Fatalf("after start: %s", s.Phase)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the waiting phone never heard the game start")
	}

	rd, _ := room.NeedPicture()
	if rd == nil {
		t.Fatal("no cover wanted")
	}
	room.SetPicture(rd, image.NewNRGBA(image.Rect(0, 0, 64, 64)), time.Now())
	room.Tick(time.Now().Add(pmodeIntroFor))
	s := state(ann, 0)
	if s.Phase != "reveal" || s.Img == "" {
		t.Fatalf("reveal: %+v", s)
	}
	res, err := http.Get(web.URL + "/api/pm/img?t=" + ann + "&r=" + strconv.Itoa(s.ImgR) + "&s=" + strconv.Itoa(s.ImgS))
	if err != nil {
		t.Fatal(err)
	}
	pic, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || len(pic) == 0 {
		t.Fatalf("picture: %d, %d bytes", res.StatusCode, len(pic))
	}

	answer := func(token string, right bool) {
		t.Helper()
		if code, out := post("/api/pm/buzz", `{"t":"`+token+`"}`); code != http.StatusOK {
			t.Fatalf("buzz: %d %v", code, out)
		}
		choices := state(token, 0).Me.Choices
		pick := -1
		for i, c := range choices {
			if (c == rd.card.Title) == right {
				pick = i
				break
			}
		}
		code, out := post("/api/pm/answer", `{"t":"`+token+`","choice":`+strconv.Itoa(pick)+`}`)
		if code != http.StatusOK || out["right"] != right {
			t.Fatalf("answer: %d %v", code, out)
		}
	}
	answer(ann, false)
	if code, _ := post("/api/pm/buzz", `{"t":"`+ann+`"}`); code != http.StatusConflict {
		t.Fatalf("a locked-out phone buzzed again: %d", code)
	}
	answer(bob, true)
	end := state(bob, 0)
	if end.Phase != "result" || end.Me.Score <= 0 || end.Result == nil || end.Result.Title != rd.card.Title {
		t.Fatalf("result: %+v", end)
	}

	if code, _ := post("/api/pm/leave", `{"t":"`+ann+`"}`); code != http.StatusNoContent {
		t.Fatalf("leave: %d", code)
	}
	if n := len(state(bob, 0).Players); n != 1 {
		t.Fatalf("players after leaving: %d", n)
	}
}
