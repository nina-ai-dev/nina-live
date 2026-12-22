package main

// The audio facility (wasmplug/audio.go): "audio" OP ARG asks; the events of kind 7 are kept, "audio_events" lists them.

//go:wasmimport nina audio
func hostAudio(opP, opN, argP, argN, outP, outCap uint32) int32

var audioEvents []byte

func audioTool(args []byte) uint64 {
	op, arg := args, []byte(nil)
	for i, c := range args {
		if c == ' ' {
			op, arg = args[:i], args[i+1:]
			break
		}
	}
	n := hostAudio(ptr(op), uint32(len(op)), ptr(arg), uint32(len(arg)), ptr(scratch[:]), uint32(len(scratch)))
	if n < 0 {
		return fail(string(scratch[:-n]))
	}
	return answer(out[:copy(out[:], scratch[:n])])
}

func audioEvent(p []byte) uint64 {
	audioEvents = append(append(audioEvents, p...), '\n')
	return answer(out[:0])
}
