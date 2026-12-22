// Nina embedded in her Android app (nina-pocket binds this package with fsttm-live's pkg/mobile): its own module (the
// Android-only pins: fsttm-live's mobile side, whisper's stub). It links no plugin code: her plugins are WASM modules
// loaded from the app's files or her marketplace, the same .wasm as on a desktop (plugin-unification, 2026-12-08).
module github.com/nina-ai-dev/nina-live/mobile

go 1.26.0

replace (
	github.com/ggerganov/whisper.cpp/bindings/go => ./whisper-stub // fsttm-live's local transcriber: not on a phone
	github.com/nina-ai-dev/nina-live => ../
)

require (
	github.com/metis-lang-dev/metis-runtime v0.1.1-0.20261222131229-7ca02016c91a
	github.com/nina-ai-dev/fsttm-live v0.0.0-20261222113418-6fa7ab862c86
	github.com/nina-ai-dev/nina-core v0.0.0-20261222114534-6a205b6c5f44
	github.com/nina-ai-dev/nina-live v0.6.1-0.20261208202204-3ab7d007e433
	github.com/sky-valley/pi v1.6.32
	gopkg.in/yaml.v3 v3.0.1
)

require (
	cloud.google.com/go v0.116.0 // indirect
	cloud.google.com/go/auth v0.9.3 // indirect
	cloud.google.com/go/compute/metadata v0.9.0 // indirect
	filippo.io/edwards25519 v1.2.0 // indirect
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/golang/groupcache v0.0.0-20210331224755-41bb18bfe9da // indirect
	github.com/google/go-cmp v0.7.0 // indirect
	github.com/google/s2a-go v0.1.8 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/googleapis/enterprise-certificate-proxy v0.3.4 // indirect
	github.com/gorilla/websocket v1.5.3 // indirect
	github.com/ibnHatab/fsttm/go v0.0.0-20261122153613-e28e1af02c58 // indirect
	github.com/k2-fsa/sherpa-onnx-go v1.13.6 // indirect
	github.com/k2-fsa/sherpa-onnx-go-linux v1.13.6 // indirect
	github.com/k2-fsa/sherpa-onnx-go-macos v1.13.6 // indirect
	github.com/k2-fsa/sherpa-onnx-go-windows v1.13.6 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/maxhawkins/go-webrtcvad v0.0.0-20210121163624-be60036f3083 // indirect
	github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go v0.0.0-20261222100629-ed4ebfe8292d // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/nina-ai-dev/nina-home v0.0.0-20261222132950-cd32bb10a681 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	github.com/skip2/go-qrcode v0.0.0-20200617195104-da1b6568686e // indirect
	github.com/tetratelabs/wazero v1.12.0 // indirect
	github.com/warthog618/go-gpiocdev v0.10.0 // indirect
	github.com/yalue/onnxruntime_go v1.31.0 // indirect
	go.mau.fi/libsignal v0.2.3 // indirect
	go.opencensus.io v0.24.0 // indirect
	golang.org/x/crypto v0.59.0 // indirect
	golang.org/x/mobile v0.0.0-20261117202452-47699113848a // indirect
	golang.org/x/mod v0.43.0 // indirect
	golang.org/x/net v0.63.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	golang.org/x/tools v0.53.0 // indirect
	google.golang.org/genai v1.79.1 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20260414002931-afd174a4e478 // indirect
	google.golang.org/grpc v1.82.1 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
	modernc.org/libc v1.80.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
	modernc.org/sqlite v1.63.0 // indirect
)
