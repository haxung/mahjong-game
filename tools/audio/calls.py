"""Generate original non-vocal call cues; no sampled or external audio."""
import hashlib
import json
import math
from pathlib import Path
import struct
import subprocess
import tempfile
import wave

root = Path(__file__).resolve().parents[2]
audio = root / 'web/public/audio'
rate = 44100
cues = {
    'call-chi': ('吃', [660, 880], 0.10),
    'call-pon': ('碰', [440, 440], 0.13),
    'call-kan': ('杠', [262, 330, 392], 0.14),
}
manifest = json.loads((audio / 'manifest.json').read_text())
manifest['packs']['generated-calls'] = {
    'author': 'Mahjong project',
    'source_page': 'SOURCE.md#动作提示音',
    'license': 'CC0-1.0',
    'license_url': 'https://creativecommons.org/publicdomain/zero/1.0/',
    'license_evidence': 'Original mathematical synthesis dedicated to CC0; no third-party samples.',
}
for name, (label, notes, length) in cues.items():
    samples = []
    for frequency in notes:
        for i in range(int(rate * length)):
            t = i / rate
            envelope = min(1, t / 0.005) * math.exp(-t * 24)
            tone = math.sin(math.tau * frequency * t) + 0.25 * math.sin(math.tau * frequency * 2 * t)
            samples.append(int(15000 * envelope * tone))
        samples.extend([0] * int(rate * 0.025))
    with tempfile.TemporaryDirectory() as tmp:
        wav = Path(tmp) / 'cue.wav'
        with wave.open(str(wav), 'wb') as output:
            output.setparams((1, 2, rate, 0, 'NONE', 'not compressed'))
            output.writeframes(struct.pack('<' + 'h' * len(samples), *samples))
        subprocess.run(['ffmpeg', '-v', 'error', '-y', '-i', str(wav), '-map_metadata', '-1',
                        '-codec:a', 'libmp3lame', '-b:a', '128k', str(audio / 'sfx' / (name + '.mp3'))], check=True)
    path = 'sfx/' + name + '.mp3'
    data = (audio / path).read_bytes()
    asset = {
        'id': name, 'group': '动作提示', 'label': label,
        'note': '原创合成短音，非人声。', 'pack': 'generated-calls',
        'duration_seconds': round(len(samples) / rate, 3),
        'processing': 'tools/audio/calls.py: decaying sine harmonics, mono 44100 Hz; FFmpeg libmp3lame 128k, metadata removed.',
        'files': [{'path': path, 'bytes': len(data), 'sha256': hashlib.sha256(data).hexdigest()}],
    }
    manifest['assets'] = [row for row in manifest['assets'] if row['id'] != name] + [asset]
(audio / 'manifest.json').write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + '\n')
