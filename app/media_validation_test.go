package app

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/png"
	"io"
	"os"
	"path"
	"strings"
	"testing"
)

// The fixtures use locally generated silence (FFmpeg lavfi anullsrc, 0.1 s)
// and black frames (color=black, 16 × 16, 0.2 s). The tests and the application
// can check them without FFmpeg.
func mediaFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/media-validation/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestMediaRejectsRenamedText(t *testing.T) {
	for _, kind := range []string{"audio", "video"} {
		for _, ending := range uploadTypes[kind] {
			t.Run(kind+ending, func(t *testing.T) {
				if _, err := describeMedia(kind, ending, []byte("This is a text file, not a recording.")); err == nil {
					t.Fatal("renamed text accepted as", kind, ending)
				}
			})
		}
	}
}

func mediaWAV() []byte {
	// A complete, ordinary 8 kHz, mono, 16-bit PCM recording of silence.
	b := make([]byte, 44+160)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:8], uint32(len(b)-8))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:20], 16)
	binary.LittleEndian.PutUint16(b[20:22], 1)
	binary.LittleEndian.PutUint16(b[22:24], 1)
	binary.LittleEndian.PutUint32(b[24:28], 8000)
	binary.LittleEndian.PutUint32(b[28:32], 16000)
	binary.LittleEndian.PutUint16(b[32:34], 2)
	binary.LittleEndian.PutUint16(b[34:36], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:44], 160)
	return b
}

func TestMediaContainerIdentification(t *testing.T) {
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewGray(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	mp4, err := os.ReadFile("example/water.mp4")
	if err != nil {
		t.Fatal(err)
	}
	mp3 := mediaFixture(t, "silence.mp3")
	id3 := 10
	id3 += int(mp3[6])<<21 | int(mp3[7])<<14 | int(mp3[8])<<7 | int(mp3[9])
	cases := []struct {
		name, kind, ending string
		data               []byte
	}{
		{"MPEG with ID3", "audio", ".mp3", mp3},
		{"MPEG without ID3", "audio", ".mp3", mp3[id3:]},
		{"AAC in M4A", "audio", ".m4a", mediaFixture(t, "silence.m4a")},
		{"Ogg Opus", "audio", ".ogg", mediaFixture(t, "opus.ogg")},
		{"Ogg Vorbis", "audio", ".ogg", mediaFixture(t, "vorbis.ogg")},
		{"PCM WAV", "audio", ".wav", mediaWAV()},
		{"example MP4", "video", ".mp4", mp4},
		{"VP8 WebM", "video", ".webm", mediaFixture(t, "black.webm")},
		{"fragmented MP4", "video", ".mp4", mediaFixture(t, "black-fragmented.mp4")},
		{"streaming WebM", "video", ".webm", mediaFixture(t, "black-stream.webm")},
		{"Ogg Theora identification", "video", ".ogg", mediaOggTheora()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			descriptor, err := describeMedia(tc.kind, tc.ending, tc.data)
			if err != nil || descriptor["mime"] == "" {
				t.Fatalf("real media refused: %v", err)
			}
			if tc.ending == ".ogg" && descriptor["mime"] != tc.kind+"/ogg" {
				t.Fatalf("wrong track type for Ogg: %v", descriptor["mime"])
			}
		})
	}
	for _, tc := range []struct {
		name, kind, ending string
		data               []byte
	}{
		{"image as video", "video", ".mp4", imageData.Bytes()},
		{"image as audio", "audio", ".mp3", imageData.Bytes()},
		{"audio-only MP4 as video", "video", ".mp4", mediaFixture(t, "silence.m4a")},
		{"video-only MP4 as audio", "audio", ".m4a", mp4},
		{"Ogg audio as video", "video", ".ogg", mediaFixture(t, "opus.ogg")},
		{"WAV as MP3", "audio", ".mp3", mediaWAV()},
		{"ID3 without frames", "audio", ".mp3", mp3[:id3]},
		{"truncated MP3 frame", "audio", ".mp3", mp3[id3 : id3+4]},
		{"truncated MP4", "video", ".mp4", mp4[:32]},
		{"truncated WebM", "video", ".webm", mediaFixture(t, "black.webm")[:8]},
		{"truncated WAV", "audio", ".wav", mediaWAV()[:44]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := describeMedia(tc.kind, tc.ending, tc.data)
			want := errInvalidAudio
			if tc.kind == "video" {
				want = errInvalidVideo
			}
			if !errors.Is(err, want) {
				t.Fatalf("wrong refusal: %v", err)
			}
		})
	}
	// General file uploads are deliberately outside the audio/video check.
	if _, err := describeMedia("file", ".txt", []byte("Teacher notes")); err != nil {
		t.Fatal(err)
	}
}

func mediaOggTheora() []byte {
	packet := make([]byte, 42)
	copy(packet, "\x80theora")
	copy(packet[7:], []byte{3, 2, 1})
	b := make([]byte, 28+len(packet))
	copy(b, "OggS")
	b[5] = 2
	b[26] = 1
	b[27] = byte(len(packet))
	copy(b[28:], packet)
	return b
}

func TestMediaPinnedH5PAudio(t *testing.T) {
	z, err := zip.OpenReader("../third_party/h5p/content-types.zip")
	if os.IsNotExist(err) {
		t.Skip("fetch the pinned content-types fixture to check bundled H5P audio")
	}
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	found := 0
	for _, f := range z.File {
		ending := path.Ext(f.Name)
		if ending != ".mp3" && ending != ".ogg" {
			continue
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := describeMedia("audio", ending, b); err != nil {
			t.Errorf("bundled H5P recording %s: %v", f.Name, err)
		}
		found++
	}
	if found == 0 {
		t.Fatal("no bundled H5P audio checked")
	}
	t.Logf("checked %d bundled H5P audio files", found)
}

func TestMediaShortPrefixes(t *testing.T) {
	for ending, b := range map[string][]byte{".mp3": mediaFixture(t, "silence.mp3"), ".m4a": mediaFixture(t, "silence.m4a"), ".wav": mediaWAV(), ".ogg": mediaFixture(t, "opus.ogg"), ".webm": mediaFixture(t, "black.webm"), ".mp4": mediaFixture(t, "black-fragmented.mp4")} {
		kind := "audio"
		if ending == ".mp4" || ending == ".webm" {
			kind = "video"
		}
		// Ordinary interrupted files must return without panicking. Identification
		// may succeed once complete identifying headers and samples are present.
		for n := 0; n < min(len(b), 512); n++ {
			_, _ = describeMedia(kind, ending, b[:n])
		}
	}
}

func TestMediaUploadRefusesMisleadingFiles(t *testing.T) {
	s, _ := opened(t)
	before := bytes.Clone(s.pkg.Content())
	for _, kind := range []string{"audio", "video"} {
		for _, ending := range uploadTypes[kind] {
			t.Run(kind+ending, func(t *testing.T) {
				w := post(s.frames.mux, "/ajax/files", `{"type":"`+kind+`"}`, "bad"+ending, []byte("Text document"))
				if w.Code != 422 || !strings.Contains(w.Body.String(), "Renaming a file does not convert it") {
					t.Fatalf("misleading upload accepted: %s %d %s", ending, w.Code, w.Body)
				}
			})
		}
	}
	if !bytes.Equal(s.pkg.Content(), before) {
		t.Fatal("refused upload changed the exercise")
	}
	if w := post(s.frames.mux, "/ajax/files", `{"type":"file"}`, "notes.txt", []byte("Teacher notes")); w.Code != 200 {
		t.Fatalf("ordinary attachment refused: %s", w.Body)
	}
	if w := post(s.frames.mux, "/ajax/files", `{"type":"audio"}`, "recording.wav", mediaWAV()); w.Code != 200 {
		t.Fatalf("ordinary recording refused: %s", w.Body)
	}
}
func TestMediaWebMTrackIntegerWidths(t *testing.T) {
	for _, entry := range [][]byte{{0xae, 0x83, 0x83, 0x81, 1}, {0xae, 0x86, 0x83, 0x84, 0, 0, 0, 1}} {
		if !webmVideoTrack(entry) {
			t.Fatal("legal padded video track type refused")
		}
	}
}

func TestMediaNonSeekableWAV(t *testing.T) {
	// FFmpeg and other non-seekable PCM writers use 0xffffffff sizes. This
	// is the same complete silent recording, not an actual truncated upload.
	for _, which := range []string{"riff", "data", "both", "odd 8-bit data"} {
		t.Run(which, func(t *testing.T) {
			b := mediaWAV()
			if which != "data" {
				binary.LittleEndian.PutUint32(b[4:8], 0xffffffff)
			}
			if which != "riff" {
				binary.LittleEndian.PutUint32(b[40:44], 0xffffffff)
			}
			if which == "odd 8-bit data" {
				b = append(b, 0x80)
				binary.LittleEndian.PutUint32(b[28:32], 8000)
				binary.LittleEndian.PutUint16(b[32:34], 1)
				binary.LittleEndian.PutUint16(b[34:36], 8)
			}
			if _, err := describeMedia("audio", ".wav", b); err != nil {
				t.Fatal("complete streaming WAV refused:", err)
			}
		})
	}
	for _, which := range []string{"no samples", "short fmt", "finite RIFF overrun", "finite data overrun", "unknown fmt"} {
		t.Run(which, func(t *testing.T) {
			b := mediaWAV()
			switch which {
			case "no samples":
				b = b[:44]
				binary.LittleEndian.PutUint32(b[4:8], 0xffffffff)
				binary.LittleEndian.PutUint32(b[40:44], 0xffffffff)
			case "short fmt":
				b = b[:20]
				binary.LittleEndian.PutUint32(b[4:8], 0xffffffff)
			case "finite RIFF overrun":
				b = b[:len(b)-1]
			case "finite data overrun":
				binary.LittleEndian.PutUint32(b[4:8], 0xffffffff)
				binary.LittleEndian.PutUint32(b[40:44], 161)
			case "unknown fmt":
				binary.LittleEndian.PutUint32(b[4:8], 0xffffffff)
				binary.LittleEndian.PutUint32(b[16:20], 0xffffffff)
			}
			if _, err := describeMedia("audio", ".wav", b); !errors.Is(err, errInvalidAudio) {
				t.Fatalf("malformed WAV accepted: %v", err)
			}
		})
	}
}
