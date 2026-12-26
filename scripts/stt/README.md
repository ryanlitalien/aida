# Speech server for voice turns

Keeps `large-v3-turbo` loaded on an NVIDIA card so a voice turn's
speech-to-text takes well under a second. aida uses it when
`serve.lmd_stt_url` is set, and falls back to whisper.cpp if it is down.

## Setup (Linux, NVIDIA driver installed, no sudo needed)

```bash
D=/mnt/storage/aida-stt; mkdir -p $D
uv venv -p 3.12 $D/venv
uv pip install -p $D/venv/bin/python 'faster-whisper==1.2.1' nvidia-cublas-cu12 'nvidia-cudnn-cu12==9.*'
$D/venv/bin/python -c "from faster_whisper import download_model; download_model('large-v3-turbo', output_dir='$D/models/large-v3-turbo')"
cp scripts/stt/server.py $D/
cp scripts/stt/aida-stt.service ~/.config/systemd/user/
systemctl --user daemon-reload && systemctl --user enable --now aida-stt
curl http://127.0.0.1:1219/health
```

Then set `lmd_stt_url: http://127.0.0.1:1219` under the profile's `serve:` in
`~/.aida/config.yaml` and restart `aida-serve`.

It listens on loopback only and never stores audio or logs transcripts.
