// catbridge-probe tries one radio, any that CAT Bridge has, without CAT Bridge itself. It reads
// the frequency, mode, split and meters for a while and prints them, so that it can be told
// what works with that radio and what doesn't.
//
// CAT Bridge and any other program on the port have to be closed, as only one program can hold it.
//
// It only reads. What it can send is a closed list: questions in ftdx5000.go, and requests in
// internal/hamlib. RTS and DTR, by which a port can key a transmitter, are off unless -rts or
// -dtr is given. To see power, SWR and ALC the operator transmits, not this program.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"catbridge/internal/hamlib"
	"catbridge/internal/serial"
)

// own is the radio that CAT Bridge speaks to without Hamlib. Its ID isn't one of Hamlib's.
var own = hamlib.Model{ID: 0, Maker: "Yaesu", Name: "FTDX-5000", Status: "CAT Bridge's own"}

// known are all radios there are to choose from, and Hamlib's rigctl. Without Hamlib it is one.
func known(exe string) ([]hamlib.Model, string, error) {
	all, err := []hamlib.Model{own}, error(nil)
	if exe == "" {
		exe, err = hamlib.Find()
	}
	if err != nil {
		return all, "", err
	}
	more, err := hamlib.List(exe)
	for _, m := range more {
		if m.Maker != own.Maker || m.Name != own.Name {
			all = append(all, m)
		}
	}
	return all, exe, err
}

func list(out io.Writer, all []hamlib.Model) {
	for _, m := range all {
		fmt.Fprintf(out, "  %s %s (%s)\n", m.Maker, m.Name, map[bool]string{true: m.Status, false: strings.ToLower(m.Status)}[m == own])
	}
}

// source is a radio by way of Hamlib.
type source interface {
	Name() string
	Readings() []hamlib.Reading
}

func show(r hamlib.Reading) string {
	n, err := strconv.ParseFloat(r.Value, 64)
	switch {
	case r.Err != nil:
		return r.Name + " -"
	case r.Name == "Frequency" && err == nil:
		return fmt.Sprintf("%.6f MHz", n/1e6)
	case r.Name == "Mode":
		return r.Value
	case r.Name == "Split" || r.Name == "Transmits":
		return r.Name + map[bool]string{true: " no", false: " yes"}[r.Value == "0"]
	case r.Name == "S" && err == nil:
		return fmt.Sprintf("S9%+.0f dB", n)
	case r.Name == "Power" && err == nil:
		return fmt.Sprintf("%.1f W", n)
	}
	return r.Name + " " + r.Value
}

func probe(r source, out io.Writer, long, every time.Duration) error {
	fmt.Fprintln(out, r.Name()+" answers.")
	has := map[string]bool{}
	wrong, most := map[string]string{}, map[string]float64{}
	rounds, asked, missed := 0, 0, 0
	var busy, slowest time.Duration
	for end := time.Now().Add(long); rounds == 0 || time.Now().Before(end); rounds++ {
		began := time.Now()
		all := r.Readings()
		line := began.Format("15:04:05.0")
		for _, v := range all {
			has[v.Name] = true
			line += "  " + show(v)
			if asked++; v.Err != nil {
				missed++
				wrong[v.Name] = v.Err.Error()
				if hamlib.Gone(v.Err) {
					fmt.Fprintln(out, line)
					return fmt.Errorf("Hamlib gave no answer to the question for %s in time", v.Name)
				}
			} else if n, err := strconv.ParseFloat(v.Value, 64); err == nil {
				if was, ok := most[v.Name]; !ok || n > was {
					most[v.Name] = n
				}
			}
		}
		took := time.Since(began)
		busy, slowest = busy+took, max(slowest, took)
		fmt.Fprintln(out, line)
		time.Sleep(every - took)
	}
	line := "Highest:"
	for _, name := range []string{"S", "Power", "SWR", "ALC"} {
		if n, ok := most[name]; ok {
			line += "  " + show(hamlib.Reading{Name: name, Value: strconv.FormatFloat(n, 'g', 4, 64)})
		}
	}
	fmt.Fprintln(out, line)
	for _, name := range []string{"Frequency", "Mode", "Split", "Transmits", "S", "Power", "SWR", "ALC"} {
		if !has[name] {
			fmt.Fprintf(out, "%s: Hamlib can't read it from this radio.\n", name)
		} else if why := wrong[name]; why != "" {
			fmt.Fprintf(out, "%s: at least once, %s.\n", name, why)
		}
	}
	fmt.Fprintf(out, "One round took %d ms on average, %d ms at most. %d of %d answers missed.\n", (busy / time.Duration(rounds)).Milliseconds(), slowest.Milliseconds(), missed, asked)
	return nil
}

// commit is what this was built from.
func commit() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" && len(s.Value) > 7 {
				return s.Value[:7]
			}
		}
	}
	return "of an unknown commit"
}

func run(out io.Writer) error {
	name := flag.String("radio", "", `the radio by name, such as "IC-7300" or "Yaesu FT-991"`)
	port := flag.String("port", "", "its CAT port, such as COM3, /dev/ttyUSB0 or /dev/cu.usbserial-1410, once it is known for sure: opening a wrong port can disturb what is on it. Never the one for PTT")
	baud := flag.Int("baud", 9600, "the port's speed, as in the radio's own menu")
	rts := flag.Bool("rts", false, "switch RTS on, which some radios wait for, many Kenwoods among them. Not on a port that does PTT: it would transmit")
	dtr := flag.Bool("dtr", false, "switch DTR on, which some CAT cables take their power from. Not on a port that does PTT: it would transmit")
	long := flag.Duration("for", 30*time.Second, "how long to read")
	every := flag.Duration("every", 500*time.Millisecond, "how often")
	names := flag.Bool("list", false, "only list the radios, or with -radio those that have it in their name. No port is opened")
	dummy := flag.Bool("dummy", false, "try it with Hamlib's own simulated radio, and no port")
	rigctl := flag.String("rigctl", "", "Hamlib's rigctl. Without it, it is looked for")
	flag.Usage = func() {
		fmt.Fprint(flag.CommandLine.Output(), "Reads one radio for a while, to see what works with it. It only asks, and never transmits.\nClose CAT Bridge and all else that uses the radio's port first. For example:\n\n  ./catbridge-probe -list -radio icom\n  ./catbridge-probe -radio \"IC-7300\" -port COM3 -baud 19200\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() > 0 {
		return fmt.Errorf("%q is one word too many: put a name of more than one in quotes", flag.Arg(0))
	}
	all, exe, none := known(*rigctl)
	some := hamlib.Choose(all, *name)
	if *names {
		if *name == "" {
			some = all
		}
		list(out, some)
		if none != nil {
			return fmt.Errorf("these are without the ones that Hamlib has: %w", none)
		}
		return nil
	}
	about := fmt.Sprintf("catbridge-probe %s, %s/%s", commit(), runtime.GOOS, runtime.GOARCH)
	if *dummy {
		if none != nil {
			return none
		}
		some, *port, *baud = []hamlib.Model{{ID: hamlib.Dummy, Name: "Dummy"}}, "", 0
	} else if *name == "" || *port == "" {
		flag.Usage()
		return errors.New("\ngive both -radio and -port")
	} else if err := serial.Check(*port, *baud); err != nil {
		return err
	}
	if len(some) != 1 {
		if len(some) > 1 {
			fmt.Fprintf(out, "%q can be any of these:\n", *name)
			list(out, some)
			return errors.New("give the full name of one")
		}
		return errors.Join(fmt.Errorf("no radio is named %q: see -list", *name), none)
	}
	if some[0] == own {
		if *dtr {
			return errors.New("-dtr isn't for the FTDX-5000")
		}
		fmt.Fprintln(out, about)
		p, err := serial.Open(*port, *baud, *rts)
		if err != nil {
			return err
		}
		defer p.Close()
		return run5000(&radio{port: p, wait: time.Second}, out, *long, *every)
	}
	fmt.Fprintf(out, "%s, Hamlib %s\n", about, hamlib.Version(exe))
	l, err := hamlib.Open(hamlib.Options{Exe: exe, ID: some[0].ID, Port: *port, Baud: *baud, RTS: *rts, DTR: *dtr})
	if err != nil {
		return err
	}
	defer l.Close()
	return probe(l, out, *long, *every)
}

func main() {
	if err := run(os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
