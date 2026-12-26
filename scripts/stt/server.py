#!/usr/bin/env python3
"""Local speech-to-text server for aida's voice turns (faster-whisper).

Keeps one Whisper model loaded on the graphics card and answers over loopback:

  GET  /health                 -> {"ok": true, "model": ..., "device": ...}
  POST /transcribe  (WAV body) -> {"text": ..., "ms": ...}
       optional header X-STT-Prompt: URL-encoded vocabulary hint

Audio is held in memory only and is never written to disk or logged.
"""
import argparse
import io
import json
import sys
import threading
import time
import wave
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import unquote

import numpy as np
from faster_whisper import WhisperModel

MAX_BYTES = 10 * 1024 * 1024
RATE = 16000


def read_wav(data):
    with wave.open(io.BytesIO(data)) as w:
        if (w.getframerate(), w.getnchannels(), w.getsampwidth()) != (RATE, 1, 2):
            raise ValueError("want 16 kHz mono 16-bit PCM")
        pcm = w.readframes(w.getnframes())
    return np.frombuffer(pcm[: len(pcm) // 2 * 2], dtype="<i2").astype(np.float32) / 32768.0


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--model", required=True)
    ap.add_argument("--port", type=int, default=1219)
    ap.add_argument("--device", default="cuda")
    ap.add_argument("--compute-type", default="int8_float16")
    args = ap.parse_args()

    model = WhisperModel(args.model, device=args.device, compute_type=args.compute_type)
    lock = threading.Lock()

    def transcribe(audio, prompt):
        with lock:
            segments, _ = model.transcribe(
                audio, language="en", beam_size=5, initial_prompt=prompt or None,
                condition_on_previous_text=False, without_timestamps=True)
            return " ".join(s.text.strip() for s in segments).strip()

    transcribe(np.zeros(RATE, dtype=np.float32), "")  # warm up before serving

    class Handler(BaseHTTPRequestHandler):
        timeout = 30

        def reply(self, code, obj):
            body = json.dumps(obj).encode()
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def do_GET(self):
            if self.path != "/health":
                return self.reply(404, {"error": "not found"})
            self.reply(200, {"ok": True, "model": args.model, "device": args.device})

        def do_POST(self):
            self.close_connection = True
            if self.path != "/transcribe":
                return self.reply(404, {"error": "not found"})
            if self.headers.get("Origin"):
                return self.reply(403, {"error": "browser requests are not accepted"})
            try:
                size = int(self.headers.get("Content-Length", ""))
            except ValueError:
                return self.reply(411, {"error": "Content-Length required"})
            if not 0 < size <= MAX_BYTES:
                return self.reply(413, {"error": "body empty or too large"})
            try:
                audio = read_wav(self.rfile.read(size))
            except (ValueError, wave.Error, EOFError) as e:
                return self.reply(400, {"error": f"bad WAV: {e}"})
            start = time.monotonic()
            try:
                text = transcribe(audio, unquote(self.headers.get("X-STT-Prompt", "")))
            except Exception as e:  # GPU errors: report so the caller falls back
                print(f"transcribe failed: {e}", file=sys.stderr, flush=True)
                return self.reply(500, {"error": "transcription failed"})
            ms = int((time.monotonic() - start) * 1000)
            print(f"audio={len(audio) / RATE:.1f}s took={ms}ms", flush=True)
            self.reply(200, {"text": text, "ms": ms})

        def log_message(self, *a):
            pass

    print(f"ready on 127.0.0.1:{args.port}", flush=True)
    ThreadingHTTPServer(("127.0.0.1", args.port), Handler).serve_forever()


if __name__ == "__main__":
    main()
