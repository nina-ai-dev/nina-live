# In nina-core, besides Nina

| What | Licence |
|---|---|
| Nina (nina-live) | GNU General Public License v3: `LICENSE` beside this file |
| fsttm-live, nina-kiosk's screens (`ui/`) | Apache-2.0. The Claudia art has its own terms: https://claudia.gallery |
| nina-narratives (her rules) | Apache-2.0 |
| metis-lang's runtime, metis-runtime, metis-worlds | see their repositories, https://github.com/metis-lang-dev |
| sherpa-onnx (`lib/libsherpa-onnx-c-api.so`) | Apache-2.0, https://github.com/k2-fsa/sherpa-onnx |
| ONNX Runtime (`lib/libonnxruntime.so`) | MIT, https://github.com/microsoft/onnxruntime |
| libsignal for Go (go.mau.fi/libsignal, in `bin/nina`: her Signal sessions) | GPL-3.0, https://github.com/tulir/libsignal-protocol-go |
| the system's libraries (the package's dependencies) | `/usr/share/doc/*/copyright` |

Go modules linked in are in nina-live's `go.mod`. No plugin is in the package, and no WhatsApp client is linked into Nina.
