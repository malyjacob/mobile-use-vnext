package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/engine"
)

func newMessageStore(t *testing.T) *Messages {
	t.Helper()
	store, err := NewMessages(t.TempDir())
	if err != nil {
		t.Fatalf("NewMessages: %v", err)
	}
	return store
}

func TestMessagesRoundTripAndRelease(t *testing.T) {
	store := newMessageStore(t)
	empty, err := store.Load()
	if err != nil || empty != nil {
		t.Fatalf("missing file: box=%v err=%v", empty, err)
	}
	box := &engine.MessageBox{
		Format: engine.MessageFormat, Version: engine.MessageVersion, NextSeq: 2,
		Messages: []engine.StoredMessage{
			{ID: "M1", Seq: 1, Title: "标题一", Message: "第一条", CreatedAt: time.Now()},
			{ID: "M2", Seq: 2, Title: "标题二", Message: "第二条", CreatedAt: time.Now()},
		},
	}
	if err := store.Save(context.Background(), box); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded == nil || loaded.NextSeq != 2 || len(loaded.Messages) != 2 ||
		loaded.Messages[1].Title != "标题二" || loaded.Messages[1].Message != "第二条" {
		t.Fatalf("round trip: %+v", loaded)
	}
	if loaded.Format != engine.MessageFormat || loaded.Version != engine.MessageVersion {
		t.Fatalf("format was not written canonically: %+v", loaded)
	}
	// Saving an acknowledged (released) queue removes the body from disk.
	if err := store.Save(context.Background(), &engine.MessageBox{NextSeq: 2,
		Messages: []engine.StoredMessage{{ID: "M2", Seq: 2, Title: "标题二", Message: "第二条", CreatedAt: time.Now()}}}); err != nil {
		t.Fatalf("Save after ack: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(store.path), "messages.json"))
	if err != nil {
		t.Fatalf("read message file: %v", err)
	}
	if strings.Contains(string(data), "第一条") || strings.Contains(string(data), "标题一") {
		t.Fatal("acknowledged message body remained on disk")
	}
	if !strings.Contains(string(data), `"version":2`) {
		t.Fatalf("expected version 2 on disk: %s", data)
	}
}

func TestMessagesLoadsLegacyV1AndSavesV2(t *testing.T) {
	store := newMessageStore(t)
	created := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	v1 := `{"format":"mobile-use-vnext-messages","version":1,"next_seq":3,"messages":[{"id":"M3","seq":3,"text":"历史旧正文","created_at":"` + created.Format(time.RFC3339) + `"}]}`
	if err := os.WriteFile(store.path, []byte(v1), 0o600); err != nil {
		t.Fatalf("write v1 file: %v", err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load v1: %v", err)
	}
	if loaded == nil || loaded.Version != engine.MessageVersion || loaded.NextSeq != 3 || len(loaded.Messages) != 1 {
		t.Fatalf("unexpected migrated box: %+v", loaded)
	}
	if loaded.Messages[0].ID != "M3" || loaded.Messages[0].Title != "" || loaded.Messages[0].Message != "历史旧正文" {
		t.Fatalf("unexpected migrated item: %+v", loaded.Messages[0])
	}
	loaded.NextSeq = 4
	loaded.Messages = append(loaded.Messages, engine.StoredMessage{
		ID: "M4", Seq: 4, Title: "新标题", Message: "新正文", CreatedAt: created.Add(time.Minute),
	})
	if err := store.Save(context.Background(), loaded); err != nil {
		t.Fatalf("Save migrated v2: %v", err)
	}
	data, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatalf("read saved v2: %v", err)
	}
	if !strings.Contains(string(data), `"version":2`) || strings.Contains(string(data), `"text":`) {
		t.Fatalf("saved file must be v2 without text field: %s", data)
	}
	reloaded, err := store.Load()
	if err != nil {
		t.Fatalf("reload v2: %v", err)
	}
	if len(reloaded.Messages) != 2 || reloaded.Messages[0].Title != "" || reloaded.Messages[0].Message != "历史旧正文" ||
		reloaded.Messages[1].Title != "新标题" || reloaded.Messages[1].Message != "新正文" {
		t.Fatalf("reloaded v2 mismatch: %+v", reloaded)
	}
}

func TestMessagesRejectUnreadableOrOversizedFiles(t *testing.T) {
	store := newMessageStore(t)
	created := time.Now().UTC().Format(time.RFC3339)
	for name, body := range map[string]string{
		"unknown-v1-member":   `{"format":"mobile-use-vnext-messages","version":1,"next_seq":1,"messages":[],"unknown":1}`,
		"unknown-v2-member":   `{"format":"mobile-use-vnext-messages","version":2,"next_seq":1,"messages":[],"unknown":1}`,
		"v2-carries-old-text": `{"format":"mobile-use-vnext-messages","version":2,"next_seq":1,"messages":[{"id":"M1","seq":1,"title":"t","message":"m","text":"old","created_at":"` + created + `"}]}`,
		"duplicate-version":   `{"format":"mobile-use-vnext-messages","version":1,"version":2,"next_seq":1,"messages":[]}`,
		"foreign-format":      `{"format":"other","version":2,"next_seq":1,"messages":[]}`,
		"unsupported-version": `{"format":"mobile-use-vnext-messages","version":99,"next_seq":1,"messages":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(store.path, []byte(body), 0o600); err != nil {
				t.Fatalf("write file: %v", err)
			}
			if _, err := store.Load(); err == nil {
				t.Fatalf("%s was accepted", name)
			}
		})
	}
	if err := os.WriteFile(store.path, make([]byte, MaxMessagesBytes+1), 0o600); err != nil {
		t.Fatalf("write oversized file: %v", err)
	}
	if _, err := store.Load(); err == nil {
		t.Fatal("oversized message file was accepted")
	}
}

func TestMessagesSaveRejectsOversizedSnapshot(t *testing.T) {
	store := newMessageStore(t)
	box := &engine.MessageBox{NextSeq: 1, Messages: []engine.StoredMessage{
		{ID: "M1", Seq: 1, Title: "t", Message: strings.Repeat("x", MaxMessagesBytes), CreatedAt: time.Now()},
	}}
	if err := store.Save(context.Background(), box); err == nil {
		t.Fatal("oversized snapshot was written")
	}
}
