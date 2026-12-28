package ftdx5000

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Sim is a simulated FTDX-5000: it takes and gives bytes as one on a serial port does.
// Its meters are what Set says. It never says it transmits because it was told to over CAT:
// it notes that (Keyed), which is never to happen.
type Sim struct {
	mu     sync.Mutex
	in     string
	out    []byte
	come   chan struct{}
	at     SimState
	slow   time.Duration
	ready  time.Time // when the answer has come over the line
	closed bool
	keyed  []string
	more   map[string]string // other settings, as last set
}

// SimState is what the simulated one has.
type SimState struct {
	A, B     int
	MA, MB   byte
	Split    bool
	On       bool // it transmits
	S        int  // the meters, 0 to 255
	Power    int
	SWR      int
	ALC      int
	Silent   bool // it answers nothing, as when switched off
	Antennas [2]int
	RX       [2]bool // the RX ANT jack: AN05; puts it on, AN0n; off, which isn't checked on the radio
}

// NewSim gives one that takes as long over an answer as a line of baud bits a second; 0: none.
func NewSim(baud int) *Sim {
	s := &Sim{come: make(chan struct{}, 1), more: map[string]string{}, at: SimState{A: 50313000, B: 50313000, MA: 'C', MB: 'C', S: 80, Power: 116, SWR: 40, ALC: 62, Antennas: [2]int{3, 2}}}
	if baud > 0 {
		s.slow = time.Second * 11 / time.Duration(baud) // for each character
	}
	return s
}

func (s *Sim) State() SimState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.at
}

// Set changes it, as a hand on its front would.
func (s *Sim) Set(f func(*SimState)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.at)
}

// Keyed is what was sent to it that makes a real one transmit.
func (s *Sim) Keyed() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.keyed...)
}

// Open is its port opened, again too.
func (s *Sim) Open() (io.ReadWriteCloser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed, s.in, s.out = false, "", nil
	return s, nil
}

func (s *Sim) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return nil
}

var errSimClosed = errors.New("the port is closed")

func (s *Sim) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, errSimClosed
	}
	s.in += string(b)
	for {
		c, rest, ok := strings.Cut(s.in, ";")
		if !ok {
			break
		}
		s.in = rest
		if s.at.Silent {
			continue
		}
		a := s.answer(c)
		s.out = append(s.out, a...)
		if now := time.Now(); s.ready.Before(now) {
			s.ready = now
		}
		s.ready = s.ready.Add(time.Duration(len(c)+1+len(a)) * s.slow)
	}
	select {
	case s.come <- struct{}{}:
	default:
	}
	return len(b), nil
}

// Read gives nothing, and no error, when nothing came for 50 ms, as the serial port is set.
func (s *Sim) Read(b []byte) (int, error) {
	for end := time.Now().Add(50 * time.Millisecond); ; {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return 0, errSimClosed
		}
		wait := time.Until(end)
		if len(s.out) > 0 {
			if late := time.Until(s.ready); late <= 0 {
				n := copy(b, s.out)
				s.out = s.out[n:]
				s.mu.Unlock()
				return n, nil
			} else if late < wait {
				wait = late
			}
		}
		s.mu.Unlock()
		if wait <= 0 {
			return 0, nil
		}
		select {
		case <-s.come:
		case <-time.After(wait):
		}
	}
}

var _ io.ReadWriteCloser = (*Sim)(nil)

// answer is what c, without its semicolon, gives. s.mu is held.
func (s *Sim) answer(c string) string {
	if len(c) < 2 {
		return "?;"
	}
	at, name, v := &s.at, c[:2], c[2:]
	bit := func(on bool) int {
		if on {
			return 1
		}
		return 0
	}
	switch name {
	case "ID":
		return "ID" + ID + ";"
	case "PS":
		return "PS1;"
	case "AI":
		if v == "" {
			return "AI" + max(s.more["AI"], "0") + ";"
		}
		s.more["AI"] = v
		return ""
	case "IF", "OI":
		hz, mode := at.A, at.MA
		if name == "OI" {
			hz, mode = at.B, at.MB
		}
		return fmt.Sprintf("%s001%08d+000000%c00000;", name, hz, mode)
	case "FA", "FB":
		hz := &at.A
		if name == "FB" {
			hz = &at.B
		}
		if v == "" {
			return fmt.Sprintf("%s%08d;", name, *hz)
		}
		n, err := strconv.Atoi(v)
		if err != nil || len(v) != 8 || n < 30000 || n > 60000000 {
			return "?;"
		}
		*hz = n
		return ""
	case "MD":
		m := &at.MA
		if strings.HasPrefix(v, "1") {
			m = &at.MB
		}
		switch len(v) {
		case 1:
			return fmt.Sprintf("MD%s%c;", v, *m)
		case 2:
			if Modes[v[1]] != "" {
				*m = v[1]
				return ""
			}
		}
		return "?;"
	case "FT": // set with 2 for A and 3 for B, answered with 0 and 1
		switch v {
		case "":
			return fmt.Sprintf("FT%d;", bit(at.Split))
		case "0", "2":
			at.Split = false
		case "1", "3":
			at.Split = true
		default:
			return "?;"
		}
		return ""
	case "TX":
		switch v {
		case "":
			return fmt.Sprintf("TX%d;", 2*bit(at.On)) // 2: keyed at the radio, not over CAT
		case "0":
			return ""
		}
		s.keyed = append(s.keyed, c)
		return ""
	case "MX", "AC", "KY", "PB", "VX", "KM", "LM", "CS":
		if name == "AC" && v == "" {
			return "AC000;"
		}
		if v != "" {
			s.keyed = append(s.keyed, c)
		}
		return ""
	case "SM":
		if v != "0" && v != "1" {
			return "?;"
		}
		return fmt.Sprintf("SM%s%03d;", v, at.S*bit(!at.On))
	case "RM":
		n := map[string]int{"1": at.S * bit(!at.On), "3": 0, "4": at.ALC * bit(at.On), "5": at.Power * bit(at.On), "6": at.SWR * bit(at.On), "7": 51 * bit(at.On), "8": 195, "2": 0}
		if m, ok := n[v]; ok {
			return fmt.Sprintf("RM%s%03d;", v, m)
		}
		return "?;"
	case "AN":
		if i, err := strconv.Atoi(v); err == nil && len(v) == 1 && i < 2 {
			return fmt.Sprintf("AN%d%d%d;", i, at.Antennas[i], bit(at.RX[i]))
		} else if err == nil && len(v) == 2 && i/10 < 2 && i%10 >= 1 && i%10 <= 5 {
			if at.RX[i/10] = i%10 == 5; i%10 < 5 {
				at.Antennas[i/10] = i % 10
			}
			return ""
		}
		return "?;"
	}
	k, ok := commands[name]
	if !ok {
		return "?;"
	}
	for _, q := range k.ask {
		if c == q {
			if a, ok := s.more[q]; ok {
				return a + ";"
			}
			return c + strings.Repeat("0", max(1, k.set-(len(q)-2))) + ";"
		}
	}
	if k.set > 0 && len(v) == k.set {
		for _, q := range k.ask {
			if strings.HasPrefix(c, q) {
				s.more[q] = c
			}
		}
	}
	return ""
}
