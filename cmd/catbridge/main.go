// catbridge shares one transceiver between programs, and shows its meters: a Yaesu FTDX-5000
// by its own driver, others by Hamlib. NOTES.md has why and how far it is.
//
// It never makes the radio transmit: what may be sent is a closed list (internal/ftdx5000
// and internal/hamlib), whichever program asks.
//
// It opens no COM port but the one that was named in its window or by -port: none is guessed
// or tried. A port on which the radio doesn't answer is closed and left alone, and isn't kept
// for the next start.
package main

import (
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"catbridge/internal/ftdx5000"
	"catbridge/internal/hamlib"
	"catbridge/internal/serial"
)

//go:embed web/index.html
var page embed.FS

// lateConn gives up on a program that takes nothing, so that it can't hold up the others.
type lateConn struct{ net.Conn }

func (c lateConn) Write(b []byte) (int, error) {
	c.SetWriteDeadline(time.Now().Add(time.Second))
	return c.Conn.Write(b)
}

// listen takes programs from this computer only.
func listen(addr string, serve func(io.ReadWriter, string)) (net.Listener, error) {
	l, err := net.Listen("tcp4", addr)
	if err != nil {
		return nil, err
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				name := who(c)
				if name == "" {
					name = c.RemoteAddr().String()
				}
				serve(lateConn{c}, name)
			}()
		}
	}()
	return l, nil
}

type server struct {
	b        *bridge
	sim      *ftdx5000.Sim // nil: a real radio
	link     *link         // nil: a simulated one
	ports    ports         // in use now
	ways     []way
	relay    *relay
	com      *comWays
	rigctl   string // Hamlib's; "": it is looked for
	rts, dtr bool
	quit     func()
}

func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, page, "web/index.html")
	})
	mux.HandleFunc("GET /state", s.state)
	mux.HandleFunc("GET /radios", s.radios)
	mux.HandleFunc("GET /about", s.about)
	post := func(path string, do func(*http.Request) (any, error)) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, 4096)
			a, err := do(r)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(a)
		})
	}
	post("/look", func(r *http.Request) (any, error) {
		var q struct {
			Name string `json:"name"`
			Only bool   `json:"only"`
		}
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			return nil, err
		}
		names := s.b.look(q.Name, q.Only)
		if s.link != nil {
			s.link.look(names)
		}
		return true, nil
	})
	you := &program{Name: "This window"}
	post("/send", func(r *http.Request) (any, error) {
		var q struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			return nil, err
		}
		c := strings.ToUpper(strings.TrimSuffix(strings.TrimSpace(q.Text), ";")) + ";"
		if _, err := s.b.check(c); err != nil {
			s.b.note(you, c, "", false, true)
			return nil, err
		}
		a, set, refused := s.b.pass(you, c)
		s.b.note(you, c, a, set, refused)
		if a == "" && !set {
			return nil, errSilent
		}
		return a, nil
	})
	post("/port", func(r *http.Request) (any, error) {
		var q struct {
			Radio string `json:"radio"`
			Port  string `json:"port"`
			Baud  int    `json:"baud"`
		}
		if s.link == nil {
			return nil, errors.New("the radio is a simulated one")
		}
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			return nil, err
		}
		port := strings.TrimSpace(q.Port)
		if runtime.GOOS == "windows" {
			port = strings.ToUpper(port)
		}
		return true, s.link.use(q.Radio, port, q.Baud)
	})
	post("/ports", func(r *http.Request) (any, error) {
		var q ports
		if s.link == nil {
			return nil, errors.New("the radio is a simulated one")
		}
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			return nil, err
		}
		return true, s.link.keepPorts(q)
	})
	post("/filter", func(r *http.Request) (any, error) {
		var q struct {
			Hz  int  `json:"hz"`
			Own bool `json:"ignore_sdr"`
		}
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			return nil, err
		}
		if err := checkWidth(q.Hz); err != nil {
			return nil, err
		}
		s.b.typeWidth(q.Hz, q.Own)
		if s.link != nil {
			s.link.keepWidth(q.Hz, q.Own)
		}
		return true, nil
	})
	post("/relay", func(r *http.Request) (any, error) {
		var q relayAsk
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			return nil, err
		}
		return s.relay.do(q)
	})
	post("/com", func(r *http.Request) (any, error) {
		var q struct {
			comSet
			Drop bool `json:"drop"`
		}
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			return nil, err
		}
		if q.Port = strings.TrimSpace(q.Port); runtime.GOOS == "windows" {
			q.Port = strings.ToUpper(q.Port)
		}
		if q.Drop {
			return true, s.com.drop(q.Port)
		}
		if q.Baud == 0 {
			q.Baud = comBaud
		}
		return true, s.com.add(q.comSet)
	})
	post("/dde", func(r *http.Request) (any, error) {
		var q struct {
			On bool `json:"on"`
		}
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			return nil, err
		}
		s.b.nulls.useDDE(q.On)
		if s.link != nil {
			s.link.keepDDE(q.On)
		}
		return true, nil
	})
	mux.HandleFunc("GET /icon.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(iconPNG(64, iconOn))
	})
	post("/quit", func(*http.Request) (any, error) {
		time.AfterFunc(200*time.Millisecond, s.quit) // once the window has its answer
		return true, nil
	})
	post("/again", func(*http.Request) (any, error) {
		if !s.b.state().Stopped {
			return nil, errors.New("it is trying already")
		}
		select {
		case s.b.again <- true:
		default:
		}
		return true, nil
	})
	post("/sim", func(r *http.Request) (any, error) {
		var q struct {
			S, Power, SWR *int
			TX, Silent    *bool
			Turn          int
		}
		if s.sim == nil {
			return nil, errors.New("the radio isn't a simulated one")
		}
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			return nil, err
		}
		s.sim.Set(func(a *ftdx5000.SimState) {
			for _, v := range []struct{ from, to *int }{{q.S, &a.S}, {q.Power, &a.Power}, {q.SWR, &a.SWR}} {
				if v.from != nil {
					*v.to = max(0, min(255, *v.from))
				}
			}
			if q.TX != nil {
				a.On = *q.TX
			}
			if q.Silent != nil {
				a.Silent = *q.Silent
			}
			if hz := a.A + q.Turn; hz >= 30000 && hz <= 60000000 {
				a.A = hz
			}
		})
		return s.sim.State(), nil
	})
	safe := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// By its own address only: another name for this PC would be a web site's trick.
		if h, _, _ := net.SplitHostPort(r.Host); h != "127.0.0.1" && h != "localhost" {
			http.Error(w, "open it at 127.0.0.1", http.StatusForbidden)
			return
		}
		safe.ServeHTTP(w, r)
	})
}

// radios are those to choose from, besides the FTDX-5000.
func (s *server) radios(w http.ResponseWriter, r *http.Request) {
	out := struct {
		Hamlib string         `json:"hamlib,omitempty"` // its version, and where it is
		Say    string         `json:"say,omitempty"`
		List   []hamlib.Model `json:"list"`
	}{List: []hamlib.Model{}}
	exe, err := s.hamlib()
	if err == nil {
		var all []hamlib.Model
		if all, err = hamlib.List(exe); err == nil {
			out.List, out.Hamlib = all, hamlib.Version(exe)+", "+exe
		}
	}
	if err != nil {
		out.Say = err.Error()
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

func (s *server) hamlib() (string, error) {
	if s.rigctl != "" {
		return s.rigctl, nil
	}
	return hamlib.Find()
}

// line opens the way to a radio. Nothing is opened but the port that was named.
func (s *server) line(radio, port string, baud int) (io.ReadWriteCloser, error) {
	if radio == ownRadio {
		return serial.Open(port, baud, s.rts)
	}
	id, _ := strconv.Atoi(strings.TrimPrefix(radio, byHamlib))
	exe, err := s.hamlib()
	if err != nil {
		return nil, err
	}
	l, err := hamlib.Open(hamlib.Options{Exe: exe, ID: id, Port: port, Baud: baud, RTS: s.rts, DTR: s.dtr})
	if err != nil {
		return nil, err // not l, which would be there though it is nil
	}
	return l, nil
}

// state is all that the window shows: ?after= has the last traffic it has, ?own=1 is with
// the bridge's own questions.
// began tells one run from the next, for a window that stayed open.
var began = time.Now().UnixMilli()

func (s *server) state(w http.ResponseWriter, r *http.Request) {
	var after int
	fmt.Sscan(r.FormValue("after"), &after)
	b := s.b
	out := struct {
		Program  string             `json:"program"`
		Version  string             `json:"version"`
		System   string             `json:"system"`
		Radio    radioState         `json:"radio"`
		Programs []program          `json:"programs"`
		Traffic  []traffic          `json:"traffic"`
		Began    int64              `json:"began"`
		Choice   string             `json:"choice,omitempty"` // the radio in the settings
		Fixed    bool               `json:"fixed"`            // a simulated one, so there is nothing to choose
		Port     string             `json:"port,omitempty"`
		Baud     int                `json:"baud,omitempty"`
		Ways     []way              `json:"ways"`
		Ports    ports              `json:"ports"` // at the next start
		Later    bool               `json:"later"` // those aren't the ones in use now
		Filter   int                `json:"filter"`
		Own      bool               `json:"ignore_sdr"`
		Nulls    []nullState        `json:"nulls"`
		DDE      bool               `json:"hdsdr_dde"`
		Relay    relayState         `json:"relay"`
		COM      []comState         `json:"com"`
		Sim      *ftdx5000.SimState `json:"sim,omitempty"`
	}{Program: "catbridge", Version: version.short(), System: runtime.GOOS, Began: began, Ways: s.ways, Ports: s.ports, Programs: []program{}, Traffic: []traffic{}}
	out.Nulls = []nullState{}
	if b.nulls != nil {
		out.Nulls, out.DDE = b.nulls.state(), b.nulls.usesDDE()
	}
	out.COM = []comState{}
	if s.com != nil {
		out.COM = s.com.state()
	}
	if s.relay != nil {
		out.Relay = s.relay.state()
	}
	if s.link != nil {
		out.Choice, out.Port, out.Baud = s.link.at()
		out.Ports = s.link.ports()
		out.Later = out.Ports != s.link.began
	}
	b.mu.Lock()
	out.Radio = b.at
	for _, p := range b.programs {
		out.Programs = append(out.Programs, *p)
	}
	out.Filter, out.Own = b.widths.typed, b.widths.own
	from := b.traffic
	if r.FormValue("own") == "1" {
		from = b.own
	}
	for _, t := range from {
		if t.N > after {
			out.Traffic = append(out.Traffic, t)
		}
	}
	b.mu.Unlock()
	if out.Radio.OK && out.Radio.Mode != "" {
		out.Radio.Width, out.Radio.From = b.width(out.Radio.Mode)
	}
	out.Fixed = s.link == nil
	if s.sim != nil {
		at := s.sim.State()
		out.Sim = &at
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

func run() error {
	sim := flag.Bool("sim", false, "a simulated FTDX-5000, and no COM port")
	dummy := flag.Bool("dummy", false, "Hamlib's own simulated radio, and no COM port")
	port := flag.String("port", "", "the radio's CAT port, such as COM3, /dev/ttyUSB0 or /dev/cu.usbserial-1410, for this time. Without it, the one that was chosen in the window. Only once it is known for sure, as opening a wrong port can disturb what is on it. Never the one for PTT")
	baud := flag.Int("baud", 9600, "the speed of -port, as set in the radio")
	rts := flag.Bool("rts", false, "switch RTS on, which some radios wait for: an FTDX-5000 with menu 034 on, many Kenwoods. Not on a port that does PTT: it would transmit")
	dtr := flag.Bool("dtr", false, "switch DTR on, which some CAT cables take their power from; not for the FTDX-5000. Not on a port that does PTT")
	rigctl := flag.String("rigctl", "", "Hamlib's rigctl, for this time. Without it, the one in the settings, or else it is looked for")
	at := map[*int]*int{} // the flags, and what they change
	p := ports{}
	for _, v := range []struct {
		to         *int
		name, what string
	}{{&p.Page, "http", "the window's page"}, {&p.Commander, "commander", "programs set to DXLab Commander, with Commander closed"},
		{&p.Hamlib, "hamlib", "programs set to Hamlib NET rigctl"}, {&p.Yaesu, "yaesu", "programs that speak an FTDX-5000's CAT over TCP"}} {
		at[flag.Int(v.name, -1, "the port at 127.0.0.1 for "+v.what+", for this time: 0 for none. Without it, the one in the settings")] = v.to
	}
	ddeOn := flag.Bool("dde", true, "Commander's DDE link, for DXKeeper and DXLab's other programs. Off in a second CAT Bridge, for a second transceiver, as that link has room for one")
	window := flag.Bool("window", true, "open the window")
	file := flag.String("settings", settingsFile(), "where what was chosen in the window is kept")
	icon := flag.String("icon", "", "only write the program's icon to this file")
	flag.Parse()
	title := "CAT Bridge" // the page's, by which its window is found
	if *sim || *dummy {
		title += ", simulated"
	}
	if *icon != "" {
		return os.WriteFile(*icon, iconFile(), 0o644)
	}
	if *sim && *dummy || (*sim || *dummy) && *port != "" {
		return errors.New("want one of -sim and -dummy, simulated radios, or -port with the real one's. No port was opened")
	}
	if *port != "" {
		if err := serial.Check(*port, *baud); err != nil {
			return err
		}
	}
	kept := settings{Radio: ownRadio, Ports: usual}
	kept.Ports.Commander = 0 // a simulated radio takes it only when it is told to
	if !*sim && !*dummy {
		var err error
		if kept, err = loadSettings(*file); err != nil {
			return err
		}
	}
	p = kept.Ports
	for n, to := range at {
		if *n >= 0 {
			*to = *n
		}
	}
	if err := p.check(); err != nil {
		return err
	}
	url := "http://" + address(p.Page) + "/"
	l, err := net.Listen("tcp4", address(p.Page))
	if err != nil {
		if running(url) && *window {
			return openWindow(url, title) // it runs already: only show it
		}
		return fmt.Errorf("the window's port is taken. Start this with -http and another, or change it in %s.\n\n%w", *file, err)
	}
	if p.Commander != 0 {
		if err := free(address(p.Commander)); err != nil {
			return err
		}
	}
	quit, once := make(chan struct{}), sync.Once{}
	stopNow := func() { once.Do(func() { close(quit) }) }
	s := &server{ways: []way{}, ports: p, rigctl: kept.Hamlib, rts: *rts, dtr: *dtr, quit: stopNow}
	if *rigctl != "" {
		s.rigctl = *rigctl
	}
	var b *bridge
	what := "a simulated FTDX-5000"
	if *sim {
		s.sim = ftdx5000.NewSim(9600)
		b = newBridge(s.sim.Open)
	} else if *dummy {
		what = "Hamlib's simulated radio"
		b = newBridge(func() (io.ReadWriteCloser, error) { return s.line(byHamlib+strconv.Itoa(hamlib.Dummy), "", 0) })
	} else {
		s.link = &link{file: *file, line: s.line, radio: kept.Radio, kept: kept, began: kept.Ports, port: kept.Port, baud: kept.Baud}
		if *port != "" {
			s.link.port, s.link.baud = *port, *baud
		}
		b = newBridge(s.link.open)
		b.typeWidth(kept.Filter, kept.Own)
		b.found, s.link.b = s.link.found, b
		for _, name := range kept.Look {
			b.look(name, true)
		}
		if what = "the radio on " + s.link.port; s.link.port == "" {
			what = "no port chosen yet"
		}
	}
	s.b = b
	defer b.close()
	b.ways, b.nulls = p, newNullCATs(b)
	defer b.nulls.close()
	b.nulls.useDDE(!kept.NoDDE)
	secret := ""
	if s.link != nil {
		secret = relayFile(*file)
	}
	if s.relay, err = newRelay(b.nulls, secret); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	s.relay.start()
	defer s.relay.close()
	s.com = newComWays(b, b.nulls)
	defer s.com.close()
	if s.link != nil {
		s.com.taken = func() string { _, port, _ := s.link.at(); return port }
		for _, c := range kept.COM {
			if err := s.com.add(c); err != nil {
				fmt.Fprintln(os.Stderr, "A COM port for programs:", err)
			}
		}
		s.com.keep = s.link.keepCOM
	}
	for _, v := range []struct {
		name  string
		port  int
		serve func(io.ReadWriter, string)
	}{{"DXLab Commander", p.Commander, b.serveDXLab}, {"Hamlib NET rigctl", p.Hamlib, b.serveRigctl}, {"Yaesu CAT over TCP", p.Yaesu, b.serveCAT}} {
		if v.port == 0 {
			continue
		}
		w := way{Name: v.name, Addr: address(v.port)}
		if in, err := listen(w.Addr, v.serve); err != nil { // the window says so, and has the place to choose another
			w.Say = "another program has it"
			fmt.Fprintln(os.Stderr, v.name+":", err)
		} else {
			defer in.Close()
		}
		s.ways = append(s.ways, w)
	}
	go b.run()
	fmt.Printf("CAT Bridge, with %s: %s\n", what, url)
	for _, w := range s.ways {
		fmt.Printf("%s: %s %s\n", w.Name, w.Addr, w.Say)
	}
	ended := make(chan error, 1)
	go func() { ended <- http.Serve(l, s.handler()) }()
	if *window {
		if err := openWindow(url, title); err != nil {
			fmt.Fprintln(os.Stderr, "The window:", err)
		}
	}
	left := make(chan struct{})
	var ddeGone []<-chan struct{}
	ddeQuit := make(chan struct{})
	defer func() { // the programs are told that it goes
		end := time.After(2 * time.Second)
		for _, gone := range ddeGone {
			select {
			case <-gone:
			case <-end:
				return
			}
		}
	}()
	defer close(ddeQuit)
	if p.Commander != 0 && !*sim && !*dummy && *ddeOn { // a simulated radio's frequency has no place in a log
		gone, err := serveDDE(&dde{b: b, service: ddeName, topics: []string{"DDEServer", "CIV_CommanderUI"}, programs: ddePrograms}, ddeQuit)
		if err != nil {
			fmt.Fprintln(os.Stderr, "Commander's DDE link:", err)
		}
		ddeGone = append(ddeGone, gone)
	}
	gone, err := serveDDE(b.nulls.hrdLink(hrdName), ddeQuit) // there only while a receiver gives I/Q
	if err != nil {
		fmt.Fprintln(os.Stderr, "HDSDR's DDE link:", err)
	}
	ddeGone = append(ddeGone, gone)
	defer close(left)
	if err := tray(b.short, func() { go openWindow(url, title) }, stopNow, left); err != nil {
		fmt.Fprintln(os.Stderr, "The icon by the clock:", err)
	}
	defer trayGone()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	if !signal.Ignored(syscall.SIGHUP) { // nohup has it go on when its terminal closes
		signal.Notify(stop, syscall.SIGHUP)
	}
	select {
	case err := <-ended:
		return err
	case <-stop:
		return nil
	case <-quit:
		return nil
	}
}

// free is whether nothing answers at addr. Windows would let this program listen there beside
// Commander, which listens for the whole network, and take its programs away from it.
func free(addr string) error {
	c, err := net.DialTimeout("tcp4", addr, time.Second)
	if err != nil {
		return nil
	}
	name := who(c)
	c.Close()
	if name == "" {
		name = "a program"
	}
	return fmt.Errorf("%s has %s already. Close it first, or start this with -commander 0 to leave that to it. No COM port was opened", name, addr)
}

// short is what the icon by the clock shows.
func (b *bridge) short() (text string, on, tx bool) {
	s := b.state()
	if !s.OK {
		return "CAT Bridge: the radio isn't connected", false, false
	}
	text = fmt.Sprintf("CAT Bridge: %d.%03d %03d %s", s.Hz/1000000, s.Hz/1000%1000, s.Hz%1000, s.Mode)
	if s.TX {
		text += ", on the air"
	}
	return text, true, s.TX
}

func running(url string) bool {
	c := http.Client{Timeout: 2 * time.Second}
	r, err := c.Get(url + "state?after=999999999")
	if err != nil {
		return false
	}
	defer r.Body.Close()
	var a struct{ Program string }
	return json.NewDecoder(r.Body).Decode(&a) == nil && a.Program == "catbridge"
}

func main() {
	if err := run(); err != nil {
		tell(err)
		os.Exit(1)
	}
}
