package server

import "testing"

func TestPlaysAlone(t *testing.T) {
	for page, want := range map[string]bool{
		"<video id=\"a\"\n controls preload><source src=\"v.webm\"></video>": true,
		`<video controls src=v.mp4></video>`:                                 true,
		`<video class="video-js"><source src="v.webm"></video>`:              false,
		`<video controls></video><script src="player.js"></script>`:          false,
		`<div id="app"></div><script src="app.js"></script>`:                 false,
	} {
		if got := playsAlone([]byte(page)); got != want {
			t.Errorf("%q: %v", page, got)
		}
	}
}
