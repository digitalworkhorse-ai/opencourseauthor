package app

import (
	"bytes"
	"encoding/binary"
	"errors"
)

var (
	errInvalidAudio = errors.New("Choose a real MP3, M4A, Ogg or WAV audio file. Renaming a file does not convert it.")
	errInvalidVideo = errors.New("Choose a real MP4, WebM or Ogg video file. Renaming a file does not convert it.")
)

// Check plausible media containers before adding bytes or editing any uses.
// Like DecodeConfig for pictures, this identifies the format. Playback
// also depends on the codec and the browser.
func checkMedia(kind, ending string, b []byte) error {
	if kind == "audio" {
		ok := false
		switch ending {
		case ".mp3":
			ok = mp3Audio(b)
		case ".m4a":
			ok = mp4Media(b, "soun")
		case ".ogg":
			ok = oggMedia(b, false)
		case ".wav":
			ok = waveAudio(b)
		}
		if !ok {
			return errInvalidAudio
		}
	} else if kind == "video" {
		ok := false
		switch ending {
		case ".mp4":
			ok = mp4Media(b, "vide")
		case ".webm":
			ok = webmVideo(b)
		case ".ogg":
			ok = oggMedia(b, true)
		}
		if !ok {
			return errInvalidVideo
		}
	}
	return nil
}

func mp3Audio(b []byte) bool {
	// ID3v2 sizes exclude the header and, in v2.4, the optional footer.
	for bytes.HasPrefix(b, []byte("ID3")) {
		if len(b) < 10 || b[3] < 2 || b[3] > 4 {
			return false
		}
		n := 0
		for _, c := range b[6:10] {
			if c&128 != 0 {
				return false
			}
			n = n<<7 | int(c)
		}
		n += 10
		if b[3] == 4 && b[5]&16 != 0 {
			n += 10
		}
		if n > len(b) {
			return false
		}
		b = b[n:]
	}
	if len(b) < 4 || b[0] != 255 || b[1]&224 != 224 || b[1]&6 != 2 {
		return false
	}
	version, rate, index := (b[1]>>3)&3, (b[2]>>2)&3, b[2]>>4
	if version == 1 || rate == 3 || index == 15 {
		return false
	}
	// Free-format MPEG audio has no bitrate index.
	if index == 0 {
		return len(b) > 4
	}
	bitrates := [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}
	sampleRate := [3]int{44100, 48000, 32000}[rate]
	coefficient := 144000
	if version != 3 {
		bitrates = [16]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}
		sampleRate /= 2
		coefficient = 72000
		if version == 0 {
			sampleRate /= 2
		}
	}
	frame := coefficient*bitrates[index]/sampleRate + int((b[2]>>1)&1)
	return frame >= 4 && frame <= len(b)
}

func waveAudio(b []byte) bool {
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return false
	}
	declared := binary.LittleEndian.Uint32(b[4:8])
	size := uint64(declared) + 8
	// Non-seekable WAV writers cannot go back and fill in the sizes. Their
	// sentinel means "to EOF", bounded here by the complete uploaded bytes.
	if declared == 0xffffffff {
		size = uint64(len(b))
	}
	if size < 12 || size > uint64(len(b)) {
		return false
	}
	b = b[12:size]
	format, samples := false, false
	for len(b) > 0 {
		if len(b) < 8 {
			return false
		}
		n := uint64(binary.LittleEndian.Uint32(b[4:8]))
		padded := n + (n & 1)
		if string(b[:4]) == "data" && n == 0xffffffff {
			n = uint64(len(b) - 8)
			padded = n // An unknown-length final data chunk extends exactly to EOF.
		}
		if padded > uint64(len(b)-8) {
			return false
		}
		switch string(b[:4]) {
		case "fmt ":
			format = n >= 16 && binary.LittleEndian.Uint16(b[8:10]) != 0 && binary.LittleEndian.Uint16(b[10:12]) != 0 && binary.LittleEndian.Uint32(b[12:16]) != 0
		case "data":
			samples = samples || n > 0
		}
		b = b[8+padded:]
	}
	return format && samples
}

// Walk ISO BMFF boxes without allocating or inspecting encoded samples.
// Both ordinary and fragmented MP4, large-size boxes and moov after mdat work.
func mediaBoxes(b []byte, visit func(string, []byte)) bool {
	for len(b) > 0 {
		if len(b) < 8 {
			return false
		}
		n, header := uint64(binary.BigEndian.Uint32(b[:4])), uint64(8)
		if n == 1 {
			if len(b) < 16 {
				return false
			}
			n = binary.BigEndian.Uint64(b[8:16])
			header = 16
		}
		if n == 0 {
			n = uint64(len(b))
		}
		if n < header || n > uint64(len(b)) {
			return false
		}
		visit(string(b[4:8]), b[header:n])
		b = b[n:]
	}
	return true
}

func mp4Media(b []byte, handler string) bool {
	brand, samples, track := false, false, false
	ok := mediaBoxes(b, func(name string, b []byte) {
		switch name {
		case "ftyp":
			brand = len(b) >= 8 && len(b)%4 == 0
		case "mdat":
			samples = samples || len(b) > 0
		case "moov":
			track = mp4Track(b, []string{"trak", "mdia", "hdlr"}, handler) || track
		}
	})
	return ok && brand && samples && track
}

func mp4Track(b []byte, path []string, handler string) bool {
	found := false
	ok := mediaBoxes(b, func(name string, b []byte) {
		if name != path[0] {
			return
		}
		if len(path) == 1 {
			found = found || len(b) >= 12 && string(b[8:12]) == handler
		} else {
			found = mp4Track(b, path[1:], handler) || found
		}
	})
	return ok && found
}

func oggMedia(b []byte, video bool) bool {
	for len(b) > 0 {
		if len(b) < 27 || string(b[:4]) != "OggS" || b[4] != 0 {
			return false
		}
		head := 27 + int(b[26])
		if head > len(b) {
			return false
		}
		n := 0
		for _, v := range b[27:head] {
			n += int(v)
		}
		if n > len(b)-head {
			return false
		}
		if b[5]&2 != 0 { // Beginning-of-stream packets identify each multiplexed track.
			packet := b[head : head+n]
			if video && len(packet) >= 42 && bytes.HasPrefix(packet, []byte("\x80theora")) {
				return true
			}
			if !video && (len(packet) >= 30 && bytes.HasPrefix(packet, []byte("\x01vorbis")) || len(packet) >= 19 && bytes.HasPrefix(packet, []byte("OpusHead")) || len(packet) >= 80 && bytes.HasPrefix(packet, []byte("Speex   ")) || len(packet) >= 9 && bytes.HasPrefix(packet, []byte("\x7fFLAC"))) {
				return true
			}
		}
		b = b[head+n:]
	}
	return false
}

// Read one EBML element. Unknown lengths are normal for a live WebM Segment
// or Cluster, where the available bytes form the remainder of the element.
func mediaEBML(b []byte) (id uint64, body, rest []byte, ok bool) {
	read := func(keep bool) (uint64, bool) {
		if len(b) == 0 || b[0] == 0 {
			return 0, false
		}
		mask, n := byte(128), 1
		for b[0]&mask == 0 {
			mask >>= 1
			n++
		}
		if n > len(b) || keep && n > 4 {
			return 0, false
		}
		v := uint64(b[0])
		if !keep {
			v &= uint64(mask - 1)
		}
		for _, c := range b[1:n] {
			v = v<<8 | uint64(c)
		}
		b = b[n:]
		if !keep && v == (uint64(1)<<(7*n))-1 {
			v = uint64(len(b))
		}
		return v, true
	}
	id, ok = read(true)
	if !ok {
		return
	}
	var n uint64
	n, ok = read(false)
	if !ok || n > uint64(len(b)) {
		ok = false
		return
	}
	return id, b[:n], b[n:], true
}

func webmVideo(b []byte) bool {
	id, header, tail, ok := mediaEBML(b)
	if !ok || id != 0x1a45dfa3 {
		return false
	}
	doc := false
	for len(header) > 0 {
		id, body, rest, ok := mediaEBML(header)
		if !ok {
			return false
		}
		header = rest
		if id == 0x4282 {
			doc = string(body) == "webm"
		}
	}
	if !doc {
		return false
	}
	for len(tail) > 0 {
		id, body, rest, ok := mediaEBML(tail)
		if !ok {
			return false
		}
		tail = rest
		if id != 0x18538067 {
			continue
		}
		track, cluster := false, false
		for len(body) > 0 {
			id, child, rest, ok := mediaEBML(body)
			if !ok {
				return false
			}
			body = rest
			if id == 0x1654ae6b {
				track = webmVideoTrack(child) || track
			}
			if id == 0x1f43b675 && len(child) > 0 {
				cluster = true
			}
			if track && cluster {
				return true
			}
		}
	}
	return false
}

func webmVideoTrack(b []byte) bool {
	for len(b) > 0 {
		id, entry, rest, ok := mediaEBML(b)
		if !ok {
			return false
		}
		b = rest
		if id != 0xae {
			continue
		}
		for len(entry) > 0 {
			id, value, rest, ok := mediaEBML(entry)
			if !ok {
				return false
			}
			entry = rest
			if id == 0x83 && len(value) > 0 && len(value) <= 8 {
				var kind uint64
				for _, c := range value {
					kind = kind<<8 | uint64(c)
				}
				if kind == 1 {
					return true
				}
			}
		}
	}
	return false
}
