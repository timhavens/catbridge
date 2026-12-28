// ftdx5000-probe reads a Yaesu FTDX-5000's frequency, mode, antennas and meters over its CAT
// port, and shows how fast that goes.
// CAT Bridge and any other program on the port have to be closed, as only one program can hold the port.
//
// It only reads. What it can send is the closed list in questions, and the lines of
// the port that can key a transmitter, RTS and DTR, are off unless -rts is given.
// To see power, SWR and ALC the operator transmits, not this program.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"catbridge/internal/serial"
)

// questions are from Yaesu's CAT manual, each in its form that only asks. TX; is left
// out: on other makes of radio it transmits.
var questions = []string{"ID;", "FA;", "FB;", "IF;", "AN0;", "AN1;", "RM1;", "RM3;", "RM4;", "RM5;", "RM6;", "RM7;", "RM8;"}

var meters = []struct{ ask, name string }{
	{"RM1;", "S"}, {"RM5;", "Power"}, {"RM6;", "SWR"}, {"RM4;", "ALC"}, {"RM3;", "Comp"}, {"RM7;", "Amps"}, {"RM8;", "Volts"},
}

var modes = map[byte]string{'1': "LSB", '2': "USB", '3': "CW", '4': "FM", '5': "AM", '6': "FSK", '7': "CW-R", '8': "PKT-L", '9': "FSK-R", 'A': "PKT-FM", 'B': "FM-N", 'C': "PKT-U"}

type radio struct {
	port io.ReadWriter // a read gives nothing when nothing came for a moment
	wait time.Duration
	rest string // came after the last answer
}

// ask gives the answer without its command and semicolon.
func (r *radio) ask(q string) (string, error) {
	if !slices.Contains(questions, q) {
		return "", fmt.Errorf("%q isn't one of the questions this may send", q)
	}
	if _, err := r.port.Write([]byte(q)); err != nil {
		return "", err
	}
	want, buf := strings.TrimSuffix(q, ";"), make([]byte, 256)
	for end := time.Now().Add(r.wait); time.Now().Before(end); {
		for {
			one, rest, ok := strings.Cut(r.rest, ";")
			if !ok {
				break
			}
			r.rest = rest
			if a, ok := strings.CutPrefix(one, want); ok {
				return a, nil
			}
			if one == "?" {
				return "", fmt.Errorf("the radio doesn't know %s", q)
			}
		}
		n, err := r.port.Read(buf)
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		r.rest += string(buf[:n])
	}
	r.rest = ""
	return "", fmt.Errorf("no answer to %s", q)
}

// meter is 0 to 255, as the radio gives it. What that is in watts isn't in the manual.
func (r *radio) meter(q string) (int, error) {
	a, err := r.ask(q)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(a)
	if err != nil || n < 0 || n > 255 {
		return 0, fmt.Errorf("%s gave %q", q, a)
	}
	return n, nil
}

func (r *radio) tuned() (string, error) {
	a, err := r.ask("IF;")
	if err != nil {
		return "", err
	}
	if len(a) < 19 {
		return "", fmt.Errorf("IF; gave %q", a)
	}
	hz, err := strconv.Atoi(a[3:11])
	if err != nil {
		return "", fmt.Errorf("IF; gave %q", a)
	}
	mode := modes[a[18]]
	if mode == "" {
		mode = "mode " + a[18:19]
	}
	return fmt.Sprintf("%.6f MHz %s", float64(hz)/1e6, mode), nil
}

func (r *radio) antenna(q string) (string, error) {
	a, err := r.ask(q)
	if err != nil {
		return "", err
	}
	if len(a) != 2 || a[0] < '1' || a[0] > '4' {
		return "", fmt.Errorf("%s gave %q", q, a)
	}
	if a[1] == '1' {
		return "ANT " + a[:1] + ", and receives on RX ANT", nil
	}
	return "ANT " + a[:1], nil
}

func run(r *radio, out io.Writer, long, every time.Duration) error {
	id, err := r.ask("ID;")
	if err != nil {
		return fmt.Errorf("%w. Is this the CAT port, is the speed the radio's (menu 032), and does it need -rts (menu 034)?", err)
	}
	if id != "0362" {
		return fmt.Errorf("this isn't an FTDX-5000: it says %q", id)
	}
	fmt.Fprintln(out, "FTDX-5000 found.")
	for _, v := range []struct{ name, ask string }{{"VFO A's antenna", "AN0;"}, {"VFO B's antenna", "AN1;"}} {
		if a, err := r.antenna(v.ask); err != nil {
			fmt.Fprintf(out, "%s: %v\n", v.name, err)
		} else {
			fmt.Fprintf(out, "%s: %s\n", v.name, a)
		}
	}
	fmt.Fprintln(out, "Meters are 0 to 255, as the radio gives them.")
	most, rounds, missed := map[string]int{}, 0, 0
	var busy, slowest time.Duration
	for end := time.Now().Add(long); time.Now().Before(end); rounds++ {
		began := time.Now()
		at, err := r.tuned()
		if err != nil {
			at, missed = err.Error(), missed+1
		}
		line := time.Now().Format("15:04:05.0") + "  " + at
		for _, m := range meters {
			n, err := r.meter(m.ask)
			if err != nil {
				line, missed = line+"  "+m.name+" -", missed+1
				continue
			}
			most[m.name] = max(most[m.name], n)
			line += fmt.Sprintf("  %s %d", m.name, n)
		}
		took := time.Since(began)
		busy, slowest = busy+took, max(slowest, took)
		fmt.Fprintln(out, line)
		time.Sleep(every - took)
	}
	if rounds == 0 {
		return nil
	}
	fmt.Fprintf(out, "Highest:")
	for _, m := range meters {
		fmt.Fprintf(out, "  %s %d", m.name, most[m.name])
	}
	fmt.Fprintf(out, "\nFrequency, mode and %d meters took %d ms on average, %d ms at most. %d answers missed.\n", len(meters), (busy / time.Duration(rounds)).Milliseconds(), slowest.Milliseconds(), missed)
	return nil
}

func main() {
	name := flag.String("port", "", "the CAT port of the radio, once it is known for sure: opening a wrong port can disturb what is on it. Never the one for PTT")
	baud := flag.Int("baud", 38400, "its speed, as in the radio's menu 032: 4800, 9600, 19200 or 38400")
	rts := flag.Bool("rts", false, "switch RTS on, which the radio waits for with menu 034 on. Not on a port that does PTT: it would transmit")
	long := flag.Duration("for", 30*time.Second, "how long to read the meters")
	every := flag.Duration("every", 500*time.Millisecond, "how often")
	flag.Parse()
	if *name == "" || !slices.Contains([]int{4800, 9600, 19200, 38400}, *baud) {
		fmt.Fprintln(os.Stderr, "Reads an FTDX-5000's meters. Close Commander first, and LP-Bridge if it runs. Give the radio's CAT port, never the PTT one:")
		flag.PrintDefaults()
		os.Exit(2)
	}
	port, err := serial.Open(*name, *baud, *rts)
	if err == nil {
		err = run(&radio{port: port, wait: time.Second}, os.Stdout, *long, *every)
		port.Close()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
