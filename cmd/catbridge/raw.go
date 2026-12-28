package main

import (
	"errors"
	"io"
	"strings"
	"sync"

	"catbridge/internal/ftdx5000"
)

// serveCAT is a program that speaks the radio's own language, as if it had the radio's port
// to itself. It ends when conn does.
func (b *bridge) serveCAT(conn io.ReadWriter, name string) {
	p := b.join(name, "Yaesu CAT")
	defer b.leave(p)
	var out sync.Mutex
	give := func(s string) {
		out.Lock()
		defer out.Unlock()
		io.WriteString(conn, s)
	}
	// What it is told goes by a queue, so that one that reads nothing holds up nobody else.
	news := make(chan string, 64)
	defer close(news)
	defer func() { // before that, as nothing may come after
		b.mu.Lock()
		defer b.mu.Unlock()
		p.tell = nil
	}()
	go func() {
		for s := range news {
			give(s)
		}
	}()
	tell := func(s string) {
		select {
		case news <- s:
		default: // it is that far behind
		}
	}
	auto, in, buf := "AI0", "", make([]byte, 512)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			return
		}
		in += strings.ToUpper(strings.NewReplacer("\r", "", "\n", "").Replace(string(buf[:n])))
		for {
			c, rest, ok := strings.Cut(in, ";")
			if !ok {
				if len(in) > 64 {
					in = "" // no command is that long
				}
				break
			}
			in = rest
			if c == "" {
				continue
			}
			// Whether it is told of changes is each program's own.
			if v, ok := strings.CutPrefix(c, "AI"); ok {
				if v == "" {
					give(auto + ";")
				} else if auto = "AI" + v; v == "0" || v == "1" {
					b.mu.Lock()
					if p.tell = nil; v == "1" {
						p.tell = tell
					}
					b.mu.Unlock()
				}
				b.note(p, c+";", "", v != "", false)
				continue
			}
			a, set, refused := b.pass(p, c+";")
			b.note(p, c+";", a, set, refused)
			if a != "" {
				give(a)
			}
		}
	}
}

// pass is one command from a program, and what it gets back: "?;" for what is refused,
// as from a radio that doesn't know it, and nothing from one that is silent.
func (b *bridge) pass(p *program, c string) (a string, set, refused bool) {
	asks, err := ftdx5000.Check(c)
	if err != nil {
		return "?;", !asks, true
	}
	if !asks {
		err = b.change(p, c)
		if errors.Is(err, errLook) {
			return "", true, true // it takes that for done, and sees at its next question that it isn't
		}
		if errors.Is(err, errUnknown) {
			return "?;", true, false
		}
		return "", true, false
	}
	a, err = b.ask(c, freshFor)
	switch {
	case errors.Is(err, errUnknown):
		return "?;", false, false
	case err != nil:
		return "", false, false
	}
	return a + ";", false, false
}
