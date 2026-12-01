package repository

import (
	"context"
	"testing"
	"time"
)

func TestStreamRepository_NilDB(t *testing.T) {
	r := New(nil)
	_, _, _, err := r.GetStream(context.Background(), "20", 1)
	if err == nil {
		t.Fatal("expected error on nil db")
	}
	err = r.SaveStream(context.Background(), "20", 1, nil, nil, "")
	if err == nil {
		t.Fatal("expected error on nil db")
	}
}

func TestStreamExpiry(t *testing.T) {
	now := time.Now()
	past := now.Add(-time.Hour)
	future := now.Add(time.Hour)

	if !isExpired(&past, now) {
		t.Fatal("expected past timestamp to be expired")
	}
	if isExpired(&future, now) {
		t.Fatal("expected future timestamp not to be expired")
	}
	if isExpired(nil, now) {
		t.Fatal("expected nil timestamp not to be expired")
	}
}
