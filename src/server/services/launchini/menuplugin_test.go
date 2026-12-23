package launchini

import (
	"bytes"
	"errors"
	"math/rand"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"godsend/infrastructure/xboxfs/xboxfstest"
)

func TestKeepMenuPlugin(t *testing.T) {
	for _, c := range []struct {
		name, in, want string
		ok             bool
	}{
		{"highest empty slot", "plugin1 = a\r\nplugin4 = \r\nplugin5 = \r\n", "plugin1 = a\r\nplugin4 = \r\nplugin5 = Hdd:\\LaunchMode.xex\r\n", true},
		{"already listed", "plugin2 = Hdd:\\x\\launchmode.XEX\r\nplugin5 = \r\n", "plugin2 = Hdd:\\x\\launchmode.XEX\r\nplugin5 = \r\n", true},
		{"commented lines are not slots", "; plugin5 = \r\nplugin1 = a\r\n", "; plugin5 = \r\nplugin1 = a\r\n", false},
		{"full", "plugin5 = b\r\n", "plugin5 = b\r\n", false},
	} {
		got, ok := KeepMenuPlugin([]byte(c.in))
		if string(got) != c.want || ok != c.ok {
			t.Errorf("%s: got %q %v, want %q %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestApplyKeepsTheMenuOnlyWhenInstalled(t *testing.T) {
	mem := xboxfstest.New("Hdd1")
	mem.Put("/Hdd1/launch_ini/A.ini", []byte("plugin5 = \r\n"))
	s := newSvc(mem)
	if _, err := s.Apply("ip", "A.ini"); err != nil {
		t.Fatal(err)
	}
	if got, _ := mem.Get(Live); strings.Contains(string(got), "LaunchMode") {
		t.Fatalf("menu added to a console that does not have it: %q", got)
	}
	mem.Put(MenuPlugin, []byte("xex"))
	if _, err := s.Apply("ip", "A.ini"); err != nil {
		t.Fatal(err)
	}
	if got, _ := mem.Get(Live); !strings.Contains(string(got), "plugin5 = Hdd:\\LaunchMode.xex\r\n") {
		t.Fatalf("menu missing: %q", got)
	}
	mem.Put("/Hdd1/launch_ini/Full.ini", []byte("plugin5 = x\r\n"))
	res, err := s.Apply("ip", "Full.ini")
	if err != nil || len(res.Warnings) != 1 {
		t.Fatalf("full slots: %+v %v", res, err)
	}
}

// The Guide menu applies modes with its own C code. It must write exactly what
// GODsend writes, so either side can take over from the other.
func TestConsolePluginWritesTheSameBytes(t *testing.T) {
	cc, err := exec.LookPath("clang")
	if err != nil {
		if cc, err = exec.LookPath("gcc"); err != nil {
			t.Skip("no C compiler")
		}
	}
	src := filepath.Join("..", "..", "..", "launchmode")
	bin := filepath.Join(t.TempDir(), "ini_cli")
	if out, err := exec.Command(cc, "-O1", "-o", bin, filepath.Join(src, "ini.c"), filepath.Join(src, "passcode.c"), filepath.Join(src, "ini_cli.c")).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	run := func(in string, args ...string) ([]byte, bool) {
		cmd := exec.Command(bin, args...)
		cmd.Stdin = strings.NewReader(in)
		out, err := cmd.Output()
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			t.Fatal(err)
		}
		return out, err == nil
	}
	pieces := []string{
		"\xef\xbb\xbf", "\r\n", "\r\n", "\n", "\r", " ", "\t", ";", "; godsend-profile: Old.ini", ";GODSEND-PROFILE:x ",
		"; godsend-relive-theme: NXE", ";godsend-relive-theme:\tBlades ", "; godsend-relive-theme: a b", "plugin1 = Hdd:\\a.xex",
		"plugin5 = ", "Plugin3=", "plugin4\t=\t ", "plugin2 = Hdd:\\LaunchMode.xex", "plugin2 = Hdd:\\NotLaunchMode.xex", "; plugin5 = ",
		"plugin6 = ", "Default = ", "Default Theme = NXE", "default theme=Metro  ", "\xc3\xa9", "\xff", "\x00", "\xed\xa0\x80", "\v",
	}
	rng := rand.New(rand.NewSource(360))
	for i := 0; i < 3000; i++ {
		var b strings.Builder
		for n := rng.Intn(14); n >= 0; n-- {
			b.WriteString(pieces[rng.Intn(len(pieces))])
			if rng.Intn(3) > 0 {
				b.WriteString("\r\n")
			}
		}
		in := b.String()
		want, err := Normalize(in, "My Mode.ini")
		if err == nil {
			want, _ = KeepMenuPlugin(want)
		}
		got, ok := run(in, "apply", "My Mode.ini")
		if ok != (err == nil) || (ok && !bytes.Equal(got, want)) {
			t.Fatalf("apply %q:\n C  %q %v\n Go %q %v", in, got, ok, want, err)
		}
		if err != nil {
			continue
		}
		if v, _ := run(string(want), "theme"); string(v) != ReLiveTheme(want) {
			t.Fatalf("theme of %q: C %q, Go %q", want, v, ReLiveTheme(want))
		}
		if v, _ := run(string(want), "applied"); string(v) != AppliedName(want) {
			t.Fatalf("applied of %q: C %q, Go %q", want, v, AppliedName(want))
		}
		mem := xboxfstest.New("Hdd1")
		mem.Put(ReLiveINI, want)
		fs := mem.Session("xbdm")
		setTheme(fs, "Kinect")
		themed, _ := mem.Get(ReLiveINI)
		if v, _ := run(string(want), "settheme", "Kinect"); !bytes.Equal(v, themed) {
			t.Fatalf("settheme on %q:\n C  %q\n Go %q", want, v, themed)
		}
	}
	for _, n := range []string{"a.ini", "A b(1)+.INI", "launch.ini", "LAUNCH.INI", ".ini", "_a.ini", "a/b.ini", "a.txt", strings.Repeat("x", 60) + ".ini", strings.Repeat("x", 61) + ".ini"} {
		if _, ok := run("a = 1", "apply", n); ok != ValidName(n) {
			t.Errorf("name %q: C %v, Go %v", n, ok, ValidName(n))
		}
	}
}
