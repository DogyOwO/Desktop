package app

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

func TestLocalDeviceLabelsMatchOS(t *testing.T) {
	cases := []struct {
		goos    string
		name    string
		heading string
		status  string
	}{
		{"darwin", "This Mac", "THIS MAC", "Switched back to this Mac"},
		{"windows", "This PC", "THIS PC", "Switched back to this PC"},
		{"linux", "This computer", "THIS COMPUTER", "Switched back to this computer"},
	}
	for _, tc := range cases {
		gotName, gotHeading, gotStatus := localDeviceLabels(tc.goos)
		if gotName != tc.name || gotHeading != tc.heading || gotStatus != tc.status {
			t.Errorf("localDeviceLabels(%q) = (%q, %q, %q), want (%q, %q, %q)", tc.goos, gotName, gotHeading, gotStatus, tc.name, tc.heading, tc.status)
		}
	}

	a := newTestApp(t)
	a.current = youtube.MusicItem{VideoID: "v1", Title: "Song"}

	tt := ui.NewTester(a.view, 1100, 900)
	tt.Frame()
	if err := tt.Click("Open the player"); err != nil {
		t.Fatal(err)
	}
	a.nowPlaying.playerShown = true
	a.nowPlaying.devicesMenu = true
	tt.Frame()
	tt.Frame()

	_, wantHeading, _ := localDeviceLabels(runtime.GOOS)
	if !tt.HasText(wantHeading) {
		t.Errorf("expected %q in device menu (%s): %q", wantHeading, runtime.GOOS, tt.Texts())
	}
	if runtime.GOOS != "darwin" && tt.HasText("THIS MAC") {
		t.Errorf("unexpected THIS MAC in %s device menu: %q", runtime.GOOS, tt.Texts())
	}
}
