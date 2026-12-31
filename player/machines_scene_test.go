package main

import "testing"

func TestMachinesParseSceneKeepsPositionAndSize(t *testing.T) {
	bodies, ok := machinesParseScene(`{"bodies":[
		{"shape":"box","x":100,"y":200,"w":80,"h":30},
		{"shape":"circle","x":300,"y":40,"r":15}]}`)
	if !ok || len(bodies) != 2 {
		t.Fatalf("parse: ok=%v bodies=%d", ok, len(bodies))
	}
	if b := bodies[0]; b.x != 100 || b.y != 200 || b.w != 80 || b.h != 30 {
		t.Errorf("box = x%v y%v w%v h%v, want 100 200 80 30", b.x, b.y, b.w, b.h)
	}
	if b := bodies[1]; b.x != 300 || b.y != 40 || b.r != 15 {
		t.Errorf("circle = x%v y%v r%v, want 300 40 15", b.x, b.y, b.r)
	}
}
