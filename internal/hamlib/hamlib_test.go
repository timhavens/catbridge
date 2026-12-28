package hamlib

import (
	"bufio"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// As a test's child this program is a rigctl, which writes down what it is asked.
func TestMain(m *testing.M) {
	if log := os.Getenv("FAKE_RIGCTL"); log != "" {
		fake(log)
		return
	}
	os.Exit(m.Run())
}

func fake(log string) {
	f, _ := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	defer f.Close()
	fmt.Fprintln(f, "args", strings.Join(os.Args[1:], " "))
	has := func(s string) bool { return strings.Contains(os.Getenv("FAKE_IS"), s) }
	if slices.Contains(os.Args, "-u") {
		yes := map[bool]string{true: "Y", false: "E"}[!has("shy")]
		vfos, tx := "VFOA VFOB MEM", "Y"
		if has("main") {
			vfos = "Sub Main MEM"
		}
		if has("notx") {
			tx = "N"
		}
		fmt.Printf("Model name:\tX-1\r\nMfg name:\tAcme\r\nPort type:\tNone\r\nSerial speed: 4800..9600 baud, 8N1, ctrl=CTS/RTS\r\nGet level: SWR(0..5/0) STRENGTH(0..60/0) RFPOWER_METER_WATTS(0..100/0) \r\nVFO list: %s \r\n"+
			"Can get PTT:\t%s\r\nCan get Split VFO:\tY\r\nCan get Split Freq:\t%s\r\nCan get Split Mode:\tY\r\n", vfos, tx, yes)
		return
	}
	if has("dead") {
		return
	}
	hz, mode, split, hzB, modeB := "432100000", "PKTUSB", "0", "7000000", "CW"
	in, prompt := bufio.NewScanner(os.Stdin), prompt
	if has("mac") {
		prompt = ""
	}
	fmt.Print("\r\n" + prompt)
	for in.Scan() {
		q := in.Text()
		if q == mark {
			fmt.Print("ChkVFO: 0\r\n\r\n" + prompt)
			continue
		}
		fmt.Fprintln(f, q)
		a, w := "", strings.Fields(q)
		switch w[0] {
		case "f":
			a = "Frequency: " + hz
		case "m":
			a = "Mode: " + mode + "\r\nPassband: 2400"
		case "i":
			a = "TX Frequency: " + hzB
		case "x":
			a = "TX Mode: " + modeB + "\r\nTX Passband: 500"
		case "s":
			a = "Split: " + split + "\r\nTX VFO: VFOB"
		case "t":
			a = "PTT: 0"
		case "l":
			a = "Level Value: " + map[string]string{"STRENGTH": "-13", "SWR": "1.5", "RFPOWER_METER_WATTS": "42.25"}[w[1]]
		case "F":
			if hz = w[1]; hz == "145000000" {
				a = "set_freq: error = a line of its own\r\nCommand rejected by the rig\r\n"
			}
			if hz == "146000000" {
				a = "set_freq: error = a line of its own\r\nCommunication timed out\r\n"
			}
			if hz == "147000000" {
				time.Sleep(time.Minute)
			}
		case "M":
			mode = w[1]
		case "I":
			hzB = w[1]
		case "X":
			modeB = w[1]
		case "S":
			split = w[1]
		}
		fmt.Print(a + "\r\n\r\n" + prompt)
	}
	fmt.Fprintln(f, "ended")
}

type stand struct {
	*Line
	log string
}

func open(t *testing.T, is string) stand {
	t.Helper()
	log := t.TempDir() + "/log"
	t.Setenv("FAKE_RIGCTL", log)
	t.Setenv("FAKE_IS", is)
	exe, _ := os.Executable()
	l, err := Open(Options{Exe: exe, ID: Dummy})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return stand{l, log}
}

func (s stand) say(t *testing.T, c string) string {
	t.Helper()
	if _, err := s.Write([]byte(c)); err != nil {
		return err.Error()
	}
	b := make([]byte, 999)
	n, _ := s.Read(b)
	return string(b[:n])
}

func (s stand) asked() []string {
	b, _ := os.ReadFile(s.log)
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func TestLine(t *testing.T) {
	for _, is := range []string{"", "mac"} {
		t.Run(is, func(t *testing.T) { testLine(t, is) })
	}
}

func testLine(t *testing.T, is string) {
	l := open(t, is)
	for _, v := range [][2]string{
		{"ID;", "ID0362;"}, {"IF;", "IF001432100000+000000C00000;"}, {"FA;", "FA432100000;"}, {"MD0;", "MD0C;"}, {"TX;", "TX0;"}, {"FT;", "FT0;"},
		{"OI;", "?;"}, {"SM0;", "SM0092;"}, {"RM5;", "RM5104;"}, {"RM6;", "RM6062;"}, {"RM4;", "?;"},
		{"FA14074000;ID;", "ID0362;"}, {"FA;", "FA14074000;"}, {"MD02;ID;", "ID0362;"}, {"IF;", "IF00114074000+000000200000;"},
		{"FB14076000;ID;", "ID0362;"}, {"MD1C;ID;", "ID0362;"}, {"OI;", "OI00114076000+000000C00000;"}, // not told to the radio yet
		{"FT3;ID;", "ID0362;"}, {"FT;", "FT1;"}, {"FB;", "FB14076000;"}, {"FB14077000;ID;", "ID0362;"}, {"OI;", "OI00114077000+000000C00000;"}, {"FT2;ID;", "ID0362;"},
		{"FA145000000;ID;", "?;ID0362;"}, {"FA146000000;ID;", ""}, // refused by the radio, and no answer
		{"TX1;", "?;"}, {"TX0;", "?;"}, {"MX1;", "?;"}, {"AC002;", "?;"}, {"KY1;", "?;"}, {"FA1407400T;", "?;"}, {"FA00000000\nT 1;", "?;"}, {"PS0;", "?;"},
	} {
		if got := l.say(t, v[0]); got != v[1] {
			t.Errorf("%q: %q, want %q", v[0], got, v[1])
		}
	}
	if v := l.Value("RM5;"); v != 42.25 {
		t.Error(v)
	}
	if got := strings.Join(l.Lacks(), " "); got != "alc" || l.Name() != "Acme X-1" {
		t.Errorf("%q %q", got, l.Name())
	}
	l.Close()
	got := l.asked()
	if got[len(got)-1] != "ended" {
		t.Error("Hamlib was left running")
	}
	order := strings.Join(got, "|")
	if !strings.Contains(order, "S 1 VFOB|I 14076000|X PKTUSB -1") || strings.Index(order, "I 14076000") < strings.Index(order, "S 1 ") {
		t.Error("where it sends was set while split was off:", order)
	}
	for _, q := range got {
		if !strings.HasPrefix(q, "args ") && q != "ended" && !requests.MatchString(q) {
			t.Errorf("asked %q", q)
		}
	}
}

// Nothing but the list gets to Hamlib, whoever asks.
func TestRequests(t *testing.T) {
	l := open(t, "")
	for _, q := range []string{"T 1", "T 0", "\\set_ptt 1", "b CQ", "\\send_morse CQ", "\\send_voice_mem 1", "G TUNE", "U TUNER 1", "w TX1;", "W TX1; 0", "\\set_powerstat 1", "f\nT 1", "F 14074000\nT 1", "f\n", "M USB 1", "L RFPOWER 1", "", "S 1 VFOA"} {
		if _, err := l.ask(q); err == nil {
			t.Errorf("%q was asked", q)
		}
	}
	if got := l.asked(); len(got) != 3 { // twice how it was started, and f
		t.Error(got)
	}
}

func TestOthers(t *testing.T) {
	t.Run("a radio that has to switch VFOs to tell", func(t *testing.T) {
		l := open(t, "shy")
		l.say(t, "FB14076000;FT3;ID;")
		if got := l.say(t, "OI;"); got != "OI00114076000+000000000000;" || slices.Contains(l.asked(), "i") {
			t.Error(got, l.asked())
		}
	})
	t.Run("Main and Sub, and no word of transmitting", func(t *testing.T) {
		l := open(t, "main notx")
		if got := l.say(t, "TX;") + l.say(t, "FT3;ID;") + l.say(t, "FT2;ID;"); got != "?;ID0362;ID0362;" || !slices.Contains(l.asked(), "S 1 Sub") || !slices.Contains(l.asked(), "S 0 Main") {
			t.Error(got, l.asked())
		}
		if l.Lacks()[0] != "tx" {
			t.Error(l.Lacks())
		}
	})
	t.Run("Hamlib hangs", func(t *testing.T) {
		defer func(w time.Duration) { askWait = w }(askWait)
		askWait = 300 * time.Millisecond
		l := open(t, "")
		if got := l.say(t, "FA147000000;ID;"); got != errGone.Error() {
			t.Error(got)
		}
	})
	t.Run("no radio", func(t *testing.T) {
		t.Setenv("FAKE_RIGCTL", t.TempDir()+"/log")
		t.Setenv("FAKE_IS", "dead")
		exe, _ := os.Executable()
		if _, err := Open(Options{Exe: exe, ID: Dummy}); err == nil || !strings.Contains(err.Error(), "-rts") {
			t.Error(err)
		}
	})
}

// With the Hamlib of this PC, if there is one, and its own simulated radio. No COM port is opened.
func TestRealHamlib(t *testing.T) {
	exe, err := Find()
	if err != nil {
		t.Skip(err)
	}
	t.Log(exe, Version(exe))
	all, err := List(exe)
	if err != nil || len(all) < 200 {
		t.Fatal(len(all), err)
	}
	for _, want := range []Model{{3073, "Icom", "IC-7300", "Stable"}, {2031, "Kenwood", "TS-590S", "Stable"}, {1035, "Yaesu", "FT-991", "Stable"}} {
		if !slices.Contains(all, want) {
			t.Error("not in the list:", want)
		}
	}
	for _, m := range all {
		if m.Maker == "" || m.Name == "" || strings.Contains(m.Name, "  ") {
			t.Errorf("%+v", m)
		}
	}
	l, err := Open(Options{Exe: exe, ID: Dummy})
	if err != nil {
		t.Fatal(err)
	}
	s := stand{Line: l}
	for _, v := range [][2]string{
		{"FA14074000;ID;", "ID0362;"}, {"FA;", "FA14074000;"}, {"MD02;ID;", "ID0362;"}, {"IF;", "IF00114074000+000000200000;"}, {"TX;", "TX0;"}, {"FT;", "FT0;"},
		{"FB14076000;ID;", "ID0362;"}, {"FT3;ID;", "ID0362;"}, {"FT;", "FT1;"}, {"FB;", "FB14076000;"}, {"FA;", "FA14074000;"}, {"FT2;ID;", "ID0362;"}, {"FT;", "FT0;"}, {"FA432100000;ID;", "ID0362;"}, {"FA;", "FA432100000;"},
	} {
		if got := s.say(t, v[0]); got != v[1] {
			t.Errorf("%q: %q, want %q", v[0], got, v[1])
		}
	}
	if got := s.say(t, "SM0;"); len(got) != 7 || got[0] == '?' {
		t.Errorf("S-meter %q", got)
	}
	start := time.Now()
	if l.Close(); time.Since(start) > quitWait {
		t.Error("it had to be ended")
	}
	nowhere := map[bool]string{true: "COM253", false: "/dev/no-such-port"}[runtime.GOOS == "windows"]
	if _, err := Open(Options{Exe: exe, ID: 3073, Port: nowhere, Baud: 19200}); err == nil || !strings.Contains(err.Error(), fmt.Sprintf(noPort, nowhere)) {
		t.Error(err)
	}
}
