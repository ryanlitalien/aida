package stt

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

type fakeSTT struct{ calls int }

func (f *fakeSTT) Transcribe(context.Context, string) (string, error) {
	f.calls++
	return "from fallback", nil
}

func tempWAV(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "a.wav")
	if err := os.WriteFile(p, []byte("wav-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRemoteTranscribe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		prompt, _ := url.PathUnescape(r.Header.Get("X-STT-Prompt"))
		if r.URL.Path != "/transcribe" || string(body) != "wav-bytes" || prompt != remoteVocabPrompt {
			t.Errorf("unexpected request: %s body=%q prompt=%q", r.URL.Path, body, prompt)
		}
		_, _ = w.Write([]byte(`{"text":" hey aida ","ms":300}`))
	}))
	defer srv.Close()
	fb := &fakeSTT{}
	got, err := (&Remote{URL: srv.URL + "/", Fallback: fb}).Transcribe(context.Background(), tempWAV(t))
	if err != nil || got != "hey aida" || fb.calls != 0 {
		t.Fatalf("got %q, %v, fallback calls %d", got, err, fb.calls)
	}
}

// An empty transcript is a real answer (silence), not a failure.
func TestRemoteEmptyTextIsNotAFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"text":""}`))
	}))
	defer srv.Close()
	fb := &fakeSTT{}
	got, err := (&Remote{URL: srv.URL, Fallback: fb}).Transcribe(context.Background(), tempWAV(t))
	if err != nil || got != "" || fb.calls != 0 {
		t.Fatalf("got %q, %v, fallback calls %d", got, err, fb.calls)
	}
}

func TestRemoteFallsBack(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	for name, h := range map[string]http.HandlerFunc{
		"server error": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) },
		"bad reply":    func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("nope")) },
		"no text":      func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("{}")) },
		"down":         nil,
	} {
		t.Run(name, func(t *testing.T) {
			u := down.URL
			if h != nil {
				srv := httptest.NewServer(h)
				defer srv.Close()
				u = srv.URL
			}
			got, err := (&Remote{URL: u, Fallback: &fakeSTT{}}).Transcribe(context.Background(), tempWAV(t))
			if err != nil || got != "from fallback" {
				t.Fatalf("got %q, %v", got, err)
			}
			if _, err := (&Remote{URL: u}).Transcribe(context.Background(), tempWAV(t)); err == nil {
				t.Fatal("want an error with no fallback")
			}
		})
	}
}
