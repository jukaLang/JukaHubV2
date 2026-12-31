package main

import (
	"testing"
	"time"
)

func TestToolReconnectGuard(t *testing.T) {
	oldTries, oldAt := toolReconnectTries, toolReconnectAt
	defer func() { toolReconnectTries, toolReconnectAt = oldTries, oldAt }()
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	toolReconnectTries, toolReconnectAt = 0, time.Time{}
	if !toolReconnectAllowed(now) {
		t.Fatal("the first reconnect was refused")
	}
	toolReconnectTries, toolReconnectAt = 1, now
	if toolReconnectAllowed(now.Add(time.Minute)) {
		t.Fatal("a reconnect inside the cooldown was allowed")
	}
	if !toolReconnectAllowed(now.Add(toolReconnectCooldown)) {
		t.Fatal("a reconnect after the cooldown was refused")
	}
	toolReconnectTries = toolReconnectRetries
	if toolReconnectAllowed(now.Add(24 * time.Hour)) {
		t.Fatal("the per-run cap did not hold")
	}
}
