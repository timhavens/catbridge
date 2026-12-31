package main

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The relay gives the null CATs of one CAT Bridge to another one, on another computer
// (2026-12-31). There they are null CATs too, so programs find them by the same ways as here:
// Commander's, Hamlib's, and HDSDR's by DDE.
//
// Only a frequency goes back. No transceiver is offered, not even one that a null CAT leads to
// (through.go), and the messages have no words for a mode, a meter or transmitting.
//
// Both ends are off at first. The one that gives waits for the others behind TLS, with a
// certificate that it made itself. Each other computer has a key of its own, shown once: it has
// that certificate's hash and a secret, so either end knows the other.
//
//	-> {"key":secret}
//	<- {"hello":true}, or {"no":why}
//	<- {"cats":[{"id","name","hz","mode","width","iq","done"}]}, over and over
//	-> {"wish":[{"id","n","hz"}]}, one for each of those

const (
	relayPort   = 7640
	relayEvery  = 100 * time.Millisecond
	relaySilent = 5 * time.Second
	relayAgain  = 5 * time.Second
	relayWait   = 2500 * time.Millisecond // for a wish to go there and back
	relayMost   = 8                       // connected at once
	relayKeys   = 20
	relayLine   = 16 << 10
	relayFirst  = 50 // a null CAT from there has its number and this one here, beside those of a receiver here
)

type relayCat struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Hz    int    `json:"hz"`
	Mode  string `json:"mode"`
	Width int    `json:"width,omitempty"`
	DDE   bool   `json:"dde,omitempty"`  // its receiver allows HDSDR's link
	Done  int    `json:"done,omitempty"` // the wish that was seen to
}

type relayWish struct {
	ID int `json:"id"`
	N  int `json:"n"`
	Hz int `json:"hz"`
}

type relayMessage struct {
	Key   string      `json:"key,omitempty"`
	Hello bool        `json:"hello,omitempty"`
	No    string      `json:"no,omitempty"`
	Cats  []relayCat  `json:"cats,omitempty"`
	Wish  []relayWish `json:"wish,omitempty"`
}

// relaySet is kept in a file of its own, as it has secrets.
type relaySet struct {
	On   bool       `json:"on"`
	Port int        `json:"port"`
	Keys []relayKey `json:"keys,omitempty"`
	Cert []byte     `json:"cert,omitempty"`
	Own  []byte     `json:"private,omitempty"`

	From    bool   `json:"from"` // this one has them from another
	Addr    string `json:"addr,omitempty"`
	FromKey string `json:"from_key,omitempty"`
}

type relayKey struct {
	Name string `json:"name"`
	Hash string `json:"hash"`
}

type relay struct {
	n    *nullCATs
	file string // "": kept in memory only
	host string // where it waits, "": everywhere

	mu     sync.Mutex
	set    relaySet
	in     net.Listener
	say    string
	here   map[string]net.Conn // by the key's name
	knocks int                 // connected and not known yet
	stop   chan struct{}       // ends the way to another
	fromOK bool
	toSay  string
}

func relayFile(settings string) string {
	if settings == "" {
		return ""
	}
	return strings.TrimSuffix(settings, ".json") + "-relay.json"
}

func newRelay(n *nullCATs, file string) (*relay, error) {
	r := &relay{n: n, file: file, set: relaySet{Port: relayPort}, here: map[string]net.Conn{}}
	if file == "" {
		return r, nil
	}
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return r, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &r.set)
	}
	if err != nil { // it stays off, and the file as it is
		r.file, r.set = "", relaySet{Port: relayPort}
		return r, fmt.Errorf("the relay's settings in %s can't be used: %w", file, err)
	}
	return r, nil
}

// start is once, with what was kept.
func (r *relay) start() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.set.On {
		r.listen()
	}
	if r.set.From {
		r.dial()
	}
}

func (r *relay) close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.shut()
	r.hang()
}

// save is with r.mu held.
func (r *relay) save() error {
	if r.file == "" {
		return nil
	}
	b, err := json.MarshalIndent(r.set, "", "  ")
	if err == nil {
		if err = os.WriteFile(r.file+".tmp", b, 0o600); err == nil {
			err = os.Rename(r.file+".tmp", r.file)
		}
	}
	return err
}

// ---- The end that gives

// shut is with r.mu held.
func (r *relay) shut() {
	if r.in != nil {
		r.in.Close()
		r.in = nil
	}
	for name, c := range r.here {
		c.Close()
		delete(r.here, name)
	}
	r.say = ""
}

// listen is with r.mu held.
func (r *relay) listen() {
	r.shut()
	cert, err := r.cert()
	if err == nil {
		r.in, err = net.Listen("tcp", net.JoinHostPort(r.host, strconv.Itoa(r.set.Port)))
	}
	if err != nil {
		r.in, r.say = nil, "it can't wait for others: "+err.Error()
		return
	}
	in, with := r.in, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13}
	go func() {
		for {
			c, err := in.Accept()
			if err != nil {
				return
			}
			go r.serve(in, tls.Server(c, with))
		}
	}()
}

// cert is with r.mu held. It is made once.
func (r *relay) cert() (tls.Certificate, error) {
	if len(r.set.Cert) == 0 {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return tls.Certificate{}, err
		}
		t := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "CAT Bridge"}, NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().AddDate(50, 0, 0)}
		cert, err := x509.CreateCertificate(rand.Reader, t, t, key.Public(), key)
		if err != nil {
			return tls.Certificate{}, err
		}
		own, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			return tls.Certificate{}, err
		}
		r.set.Cert, r.set.Own = cert, own
		if err := r.save(); err != nil {
			return tls.Certificate{}, err
		}
	}
	key, err := x509.ParsePKCS8PrivateKey(r.set.Own)
	return tls.Certificate{Certificate: [][]byte{r.set.Cert}, PrivateKey: key}, err
}

func relayHash(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}

// knows is whose key that is, "": nobody's. r.mu is held.
func (r *relay) knows(secret string) string {
	h, name := relayHash(secret), ""
	for _, k := range r.set.Keys {
		if subtle.ConstantTimeCompare([]byte(h), []byte(k.Hash)) == 1 {
			name = k.Name
		}
	}
	return name
}

func (r *relay) serve(in net.Listener, c net.Conn) {
	defer c.Close()
	r.mu.Lock()
	full := r.knocks >= relayMost || r.in != in
	if !full {
		r.knocks++
	}
	r.mu.Unlock()
	if full {
		return
	}
	c.SetDeadline(time.Now().Add(relaySilent))
	lines := relayLines(c)
	var m relayMessage
	err := lines.read(&m) // the handshake is in there
	r.mu.Lock()
	r.knocks--
	name, why := "", ""
	if err == nil {
		name = r.knows(m.Key)
	}
	switch old := r.here[name]; {
	case err != nil || r.in != in:
		name = ""
	case name == "":
		why = "that key isn't known here"
	case old == nil && len(r.here) >= relayMost:
		name, why = "", "too many are connected"
	default:
		if old != nil { // it is back before its last connection was missed
			old.Close()
		}
		r.here[name] = c
	}
	r.mu.Unlock()
	if name == "" {
		if why != "" {
			relayWrite(c, relayMessage{No: why})
		}
		return
	}
	defer func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.here[name] == c {
			delete(r.here, name)
		}
	}()
	if relayWrite(c, relayMessage{Hello: true}) != nil {
		return
	}
	g := &relayGuest{name: name, done: map[int]int{}, last: map[int]int{}, busy: map[int]bool{}}
	for tick := time.NewTicker(relayEvery); ; <-tick.C {
		c.SetDeadline(time.Now().Add(relaySilent))
		if relayWrite(c, relayMessage{Cats: r.cats(g)}) != nil {
			tick.Stop()
			return
		}
		var m relayMessage
		if lines.read(&m) != nil {
			tick.Stop()
			return
		}
		for _, w := range m.Wish {
			r.wish(g, w)
		}
	}
}

// relayGuest is one that is connected, and what it wished.
type relayGuest struct {
	name string
	mu   sync.Mutex
	last map[int]int
	done map[int]int
	busy map[int]bool
}

// cats are those that may be given: with no transceiver, and heard of just now.
func (r *relay) cats(g *relayGuest) []relayCat {
	out := []relayCat{}
	r.n.mu.Lock()
	defer r.n.mu.Unlock()
	for _, c := range r.n.all {
		if !c.offered() {
			continue
		}
		s := c.b.state()
		if !s.OK || s.Hz <= 0 {
			continue
		}
		width, _ := c.b.width(s.Mode)
		g.mu.Lock()
		out = append(out, relayCat{ID: c.id, Name: c.line.Name(), Hz: s.Hz, Mode: s.Mode, Width: width, DDE: c.dde, Done: g.done[c.id]})
		g.mu.Unlock()
	}
	slices.SortFunc(out, func(a, b relayCat) int { return a.ID - b.ID })
	return out
}

// offered is with the null CATs' mu held. One that came by a relay goes no further.
func (c *nullCAT) offered() bool { return c.way == "" && !c.far && c.id < relayFirst && c.line.fresh() }

// wish has the receiver go there. The other end says it until it is seen to.
func (r *relay) wish(g *relayGuest, w relayWish) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if w.N == 0 || w.Hz <= 0 || g.last[w.ID] == w.N || g.busy[w.ID] {
		return
	}
	r.n.mu.Lock()
	c := r.n.all[w.ID]
	ok := c != nil && c.offered()
	r.n.mu.Unlock()
	if !ok {
		return
	}
	g.last[w.ID], g.busy[w.ID] = w.N, true
	go func() {
		p := c.b.joinShort(g.name, "Relay")
		c.b.setHz(p, w.Hz)
		c.b.leaveShort(p)
		g.mu.Lock()
		defer g.mu.Unlock()
		g.done[w.ID], g.busy[w.ID] = w.N, false
	}()
}

// setHz tunes for a program that has the frequency in Hz.
func (b *bridge) setHz(p *program, hz int) (refused bool, err error) {
	_, _, refused, err = b.dxlab(p, "CmdSetFreq", ddeField("xcvrfreq", fmt.Sprintf("%d.%03d", hz/1000, hz%1000)))
	return refused, err
}

// ---- The end that gets

// hang is with r.mu held.
func (r *relay) hang() {
	if r.stop != nil {
		close(r.stop)
		r.stop = nil
	}
	r.fromOK, r.toSay = false, ""
}

// dial is with r.mu held.
func (r *relay) dial() {
	r.hang()
	stop, addr, key := make(chan struct{}), r.set.Addr, r.set.FromKey
	r.stop, r.toSay = stop, "connecting"
	say := func(ok bool, text string) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.stop == stop {
			r.fromOK, r.toSay = ok, text
		}
	}
	go func() {
		for {
			err := r.follow(addr, key, stop, func() { say(true, "") })
			select {
			case <-stop:
				return
			default:
			}
			say(false, err.Error())
			select {
			case <-stop:
				return
			case <-time.After(relayAgain):
			}
		}
	}()
}

// follow is one connection, for as long as it holds.
func (r *relay) follow(addr, key string, stop <-chan struct{}, known func()) error {
	mark, secret, err := relayParts(key)
	if err != nil {
		return err
	}
	raw, err := net.DialTimeout("tcp", addr, relaySilent)
	if err != nil {
		return errors.New("nothing answers there")
	}
	c := tls.Client(raw, &tls.Config{MinVersion: tls.VersionTLS13, InsecureSkipVerify: true, // its hash is in the key instead
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) == 1 {
				if h := sha256.Sum256(s.PeerCertificates[0].Raw); subtle.ConstantTimeCompare(h[:], mark) == 1 {
					return nil
				}
			}
			return errRelayOther
		}})
	over := make(chan struct{})
	defer close(over)
	defer c.Close()
	go func() {
		select {
		case <-stop:
			raw.Close()
		case <-over:
		}
	}()
	c.SetDeadline(time.Now().Add(relaySilent))
	lost := func(err error) error {
		if errors.Is(err, errRelayOther) {
			return errRelayOther
		}
		return errors.New("the connection was lost")
	}
	if err := relayWrite(c, relayMessage{Key: secret}); err != nil {
		return lost(err)
	}
	lines := relayLines(c)
	var m relayMessage
	if err := lines.read(&m); err != nil {
		return lost(err)
	}
	if !m.Hello {
		return errors.New("it says: " + strings.ToValidUTF8(m.No, "?"))
	}
	known()
	for {
		var m relayMessage
		if err := lines.read(&m); err != nil {
			return lost(err)
		}
		c.SetDeadline(time.Now().Add(relaySilent))
		var back relayMessage
		for _, a := range m.Cats {
			if a.ID < 1 || a.ID >= relayFirst {
				continue
			}
			if w := r.take(a); w.Hz != 0 {
				back.Wish = append(back.Wish, w)
			}
		}
		if err := relayWrite(c, back); err != nil {
			return lost(err)
		}
	}
}

// take has one from there here, as a receiver would tell of itself, and gives what a program wished.
func (r *relay) take(a relayCat) (w relayWish) {
	dde := ""
	if a.DDE {
		dde = "1"
	}
	name := a.Name
	if len(name) > 60 {
		name = name[:60]
	}
	answer, err := r.n.tellFar(map[string]string{"id": strconv.Itoa(a.ID + relayFirst), "name": strings.ToValidUTF8(name, "") + ", by relay",
		"xcvrfreq": fmt.Sprintf("%d.%03d", a.Hz/1000, a.Hz%1000), "xcvrmode": a.Mode, "width": strconv.Itoa(a.Width), "done": strconv.Itoa(a.Done), "dde": dde})
	if err != nil {
		return w // the window has why
	}
	var x int
	fmt.Sscan(answer, &x, &x, &w.N, &w.Hz)
	w.ID = a.ID
	return w
}

// ---- Keys and lines

var (
	errRelayKey   = errors.New("that isn't a whole key: copy all of it")
	errRelayOther = errors.New("another CAT Bridge than the key's is there, or it was set up anew")
)

const relayMark = "CB1-"

func relayParts(key string) (mark []byte, secret string, err error) {
	s, ok := strings.CutPrefix(strings.TrimSpace(key), relayMark)
	b, err := base64.RawURLEncoding.DecodeString(s)
	if !ok || err != nil || len(b) != 32+24 {
		return nil, "", errRelayKey
	}
	return b[:32], base64.RawURLEncoding.EncodeToString(b[32:]), nil
}

func relayWrite(w io.Writer, m relayMessage) error {
	b, err := json.Marshal(m)
	if err == nil {
		_, err = w.Write(append(b, '\n'))
	}
	return err
}

type relayReader struct{ r *bufio.Reader }

func relayLines(r io.Reader) relayReader { return relayReader{bufio.NewReaderSize(r, relayLine)} }

// read gives an error for a line that is too long.
func (l relayReader) read(m *relayMessage) error {
	b, err := l.r.ReadSlice('\n')
	if err != nil {
		return err
	}
	return json.Unmarshal(b, m)
}

// ---- The window's

type relayState struct {
	On     bool         `json:"on"`
	Port   int          `json:"port"`
	Say    string       `json:"say,omitempty"`
	Keys   []relayThere `json:"keys"`
	From   bool         `json:"from"`
	Addr   string       `json:"addr,omitempty"`
	HasKey bool         `json:"has_key"` // the key itself isn't shown again
	OK     bool         `json:"from_ok"`
	ToSay  string       `json:"from_say,omitempty"`
}

type relayThere struct {
	Name string `json:"name"`
	Here bool   `json:"here"`
}

func (r *relay) state() relayState {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := relayState{On: r.set.On, Port: r.set.Port, Say: r.say, Keys: []relayThere{}, From: r.set.From, Addr: r.set.Addr, HasKey: r.set.FromKey != "", OK: r.fromOK, ToSay: r.toSay}
	for _, k := range r.set.Keys {
		s.Keys = append(s.Keys, relayThere{k.Name, r.here[k.Name] != nil})
	}
	return s
}

type relayAsk struct {
	On   *bool   `json:"on"`
	Port *int    `json:"port"`
	Add  string  `json:"add"`  // a key for a computer of that name
	Drop string  `json:"drop"` // and its end
	From *bool   `json:"from"`
	Addr *string `json:"addr"`
	Key  *string `json:"key"` // "": the one there is
}

// do changes one thing, and gives a new key.
func (r *relay) do(q relayAsk) (key string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	was := r.set
	was.Keys = slices.Clone(r.set.Keys)
	undo := func(err error) (string, error) { r.set = was; return "", err }
	switch {
	case q.Add != "":
		name := strings.TrimSpace(q.Add)
		if name == "" || len(name) > 40 || slices.ContainsFunc(r.set.Keys, func(k relayKey) bool { return k.Name == name }) {
			return "", errors.New("give it a name of its own, of up to 40 letters")
		}
		if len(r.set.Keys) >= relayKeys {
			return "", fmt.Errorf("there are %d keys already: take one away first", relayKeys)
		}
		cert, err := r.cert()
		if err != nil {
			return undo(err)
		}
		raw := make([]byte, 24)
		rand.Read(raw)
		h := sha256.Sum256(cert.Certificate[0])
		r.set.Keys = append(r.set.Keys, relayKey{name, relayHash(base64.RawURLEncoding.EncodeToString(raw))})
		if err := r.save(); err != nil {
			was.Cert, was.Own = r.set.Cert, r.set.Own
			return undo(err)
		}
		return relayMark + base64.RawURLEncoding.EncodeToString(append(h[:], raw...)), nil
	case q.Drop != "":
		r.set.Keys = slices.DeleteFunc(r.set.Keys, func(k relayKey) bool { return k.Name == q.Drop })
		if err := r.save(); err != nil {
			return undo(err)
		}
		if c := r.here[q.Drop]; c != nil {
			c.Close()
			delete(r.here, q.Drop)
		}
	case q.On != nil:
		if q.Port != nil {
			r.set.Port = *q.Port
		}
		if r.set.Port < 1024 || r.set.Port > 65535 {
			return undo(errors.New("want a port from 1024 to 65535"))
		}
		r.set.On = *q.On
		if err := r.save(); err != nil {
			return undo(err)
		}
		if r.shut(); r.set.On {
			r.listen()
		}
	case q.From != nil:
		if q.Addr != nil {
			r.set.Addr = strings.TrimSpace(*q.Addr)
		}
		if q.Key != nil && strings.TrimSpace(*q.Key) != "" {
			r.set.FromKey = strings.TrimSpace(*q.Key)
		}
		if r.set.From = *q.From; r.set.From {
			if _, _, err := net.SplitHostPort(r.set.Addr); err != nil && r.set.Addr != "" {
				r.set.Addr = net.JoinHostPort(r.set.Addr, strconv.Itoa(relayPort))
			}
			host, port, err := net.SplitHostPort(r.set.Addr)
			if n, e := strconv.Atoi(port); err != nil || e != nil || host == "" || n < 1 || n > 65535 {
				return undo(errors.New("want the other computer's address, such as 192.168.1.20"))
			}
			if _, _, err := relayParts(r.set.FromKey); err != nil {
				return undo(err)
			}
		}
		if err := r.save(); err != nil {
			return undo(err)
		}
		if r.hang(); r.set.From {
			r.dial()
		}
	}
	return "", nil
}
