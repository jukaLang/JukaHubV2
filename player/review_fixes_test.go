package main

import (
	"bytes"
	"compress/flate"
	"io"
	"net/http"
	"testing"
)

func TestBrowserDecodeEmptyAndRawDeflate(t *testing.T) {
	var raw bytes.Buffer
	w, _ := flate.NewWriter(&raw, flate.DefaultCompression)
	w.Write([]byte("hello hello"))
	w.Close()
	for _, c := range []struct {
		encoding string
		body     []byte
		want     string
	}{{"gzip", nil, ""}, {"deflate", nil, ""}, {"deflate", raw.Bytes(), "hello hello"}} {
		resp, err := browserDecodeResponse(&http.Response{StatusCode: 302,
			Header: http.Header{"Content-Encoding": {c.encoding}},
			Body:   io.NopCloser(bytes.NewReader(c.body))})
		if err != nil {
			t.Fatalf("%s: %v", c.encoding, err)
		}
		got, err := io.ReadAll(resp.Body)
		if err != nil || string(got) != c.want {
			t.Fatalf("%s: got %q, %v; want %q", c.encoding, got, err, c.want)
		}
	}
}

// A joiner's blast arrives in several requests and reaches past their arm; the
// host applies all of it, and nothing for a player who set no charge.
func TestJlandHostAppliesAJoinersBlast(t *testing.T) {
	game := newJlandGame(7)
	room, _ := newJlandRoom("Room", "Ada")
	guest, err := room.Join("Bob")
	if err != nil {
		t.Fatal(err)
	}
	tx, ty := jlandReachCell(t, game)
	game.World.set(tx, ty, jlandTNT)
	var far jlandEdit
	for dx := -2; dx <= 2 && far.X == 0; dx++ {
		for dy := -2; dy <= 2; dy++ {
			if jlandInBlast(dx, dy) && !jlandInReachOf(game.P.X, game.P.Y, tx+dx, ty+dy) {
				far = jlandEdit{X: tx + dx, Y: ty + dy, Tile: int(jlandAir)}
				break
			}
		}
	}
	// Stand so that the charge is in reach and part of its hole is not.
	px, py := game.P.X, game.P.Y
	for step := 1.0; far.X == 0 && step < 400; step++ {
		x := px - step
		if !jlandInReachOf(x, py, tx, ty) {
			break
		}
		if !jlandInReachOf(x, py, tx+2, ty) {
			px, far = x, jlandEdit{X: tx + 2, Y: ty, Tile: int(jlandAir)}
		}
	}
	if far.X == 0 {
		t.Skip("no out-of-reach blast cell from here")
	}
	game.World.set(far.X, far.Y, jlandBrick)
	send := func(edits ...jlandEdit) {
		jlandNetHostApply(game, jlandEditReq{room: room, member: guest, x: px, y: py, edits: edits})
	}
	send(far)
	if game.World.at(far.X, far.Y) != jlandBrick {
		t.Fatal("a block out of reach was broken without a charge")
	}
	send(jlandEdit{X: tx, Y: ty, Tile: int(jlandAir)})
	send(far)
	if game.World.at(far.X, far.Y) != jlandAir {
		t.Fatal("the blast's far block was refused")
	}
}

// clearToastsForTest drops any message an earlier test left on screen, which
// would otherwise keep frames being drawn.
func clearToastsForTest() {
	currentToastMu.Lock()
	defer currentToastMu.Unlock()
	currentToast = ToastState{}
	toastQueue = nil
}
