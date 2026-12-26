package stt

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// remoteTimeout bounds one call to the speech server. The graphics card
// answers in well under a second, so past this the fallback is the better bet.
const remoteTimeout = 15 * time.Second

// remoteVocabPrompt leads with the wake phrases: large-v3-turbo otherwise
// writes "Ada" for "Aida" about half the time (3/6 vs 6/6 on test clips).
const remoteVocabPrompt = "Hey Aida. Hey Jarvis. " + defaultVocabPrompt

// Remote transcribes through a local speech server that keeps its model
// loaded on a graphics card (scripts/stt/server.py). Any failure, including
// the server being down, falls back to Fallback when one is set.
type Remote struct {
	URL      string // base URL, e.g. http://127.0.0.1:1219
	Prompt   string // vocabulary hint; empty uses remoteVocabPrompt
	Fallback interface {
		Transcribe(ctx context.Context, wavPath string) (string, error)
	}
}

// Transcribe implements the same contract as Whisper.Transcribe.
func (r *Remote) Transcribe(ctx context.Context, wavPath string) (string, error) {
	text, err := r.post(ctx, wavPath)
	if err == nil || r.Fallback == nil || ctx.Err() != nil {
		return text, err
	}
	fmt.Fprintf(os.Stderr, "stt: speech server failed (%v); using the local fallback\n", err)
	return r.Fallback.Transcribe(ctx, wavPath)
}

func (r *Remote) post(ctx context.Context, wavPath string) (string, error) {
	wav, err := os.ReadFile(wavPath)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, remoteTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(r.URL, "/")+"/transcribe", bytes.NewReader(wav))
	if err != nil {
		return "", err
	}
	prompt := r.Prompt
	if prompt == "" {
		prompt = remoteVocabPrompt
	}
	req.Header.Set("Content-Type", "audio/wav")
	req.Header.Set("X-STT-Prompt", url.PathEscape(prompt))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("speech server: %s", resp.Status)
	}
	var out struct {
		Text *string `json:"text"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("speech server reply: %w", err)
	}
	if out.Text == nil {
		return "", fmt.Errorf("speech server reply has no text field")
	}
	return strings.TrimSpace(*out.Text), nil
}
