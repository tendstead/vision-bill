package httpapi

import (
	"strings"
	"testing"
	"time"

	"github.com/tendstead/vision-bill/internal/store"
)

func TestHabitQuestion(t *testing.T) {
	e := newEnv(t, true)
	a := e.user(t, "reviewer", true)
	today := time.Now().UTC().Format(time.DateOnly)
	e.seed(t, a, receiptJSON("Shop", today, "2", "1", "2", "2", "grocery", "credit_card", "null"), "verified")
	const path = "/api/v1/statistics/habits"
	for _, body := range []map[string]string{
		{"mode": "question"}, {"mode": "question", "question": "  "}, {"mode": "question", "question": strings.Repeat("ä", 501)}, {"mode": "prices", "question": "Why?"},
	} {
		if r := e.do("POST", path, body, a.cookie); r.Code != 422 {
			t.Fatal(r.Body)
		}
	}
	if r := e.do("POST", path+"/preview", map[string]string{"mode": "question"}, a.cookie); r.Code != 200 || e.provider.chatCalls != 0 {
		t.Fatal(r.Body)
	}
	e.provider.replies = []string{"ok"}
	if r := e.do("POST", path, map[string]string{"mode": "question", "question": "What did I buy?"}, a.cookie); r.Code != 200 || e.provider.chatCalls != 1 {
		t.Fatal(r.Body)
	}
}

func TestHabitQuestionPrompt(t *testing.T) {
	f := store.HabitFilter{Mode: "question", Question: "What did I buy?", Weeks: 4}
	rows := []store.HabitRow{{Kind: "total", Currency: "EUR", Amount: "2.00", Count: 1}}
	msgs, _, n := habitMessages(rows, f, 4096)
	if n != 1 || len(msgs) != 2 || strings.Contains(msgs[0].Text, f.Question) || !strings.Contains(msgs[1].Text, f.Question) {
		t.Fatal(msgs)
	}
	f.Question = strings.Repeat("ä", 500)
	if msgs, _, _ := habitMessages(rows, f, 1600); len(msgs) != 0 {
		t.Fatal("question bypassed budget")
	}
}
