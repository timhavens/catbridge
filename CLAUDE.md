# CAT Bridge

Shares one transceiver's CAT port between programs. Go without dependencies, for Windows, Linux and macOS. `README.md` says how it is used; `NOTES.md` has how it works, what was tried on a radio and what is next. Keep both updated.

Rules:
- **It never transmits.** What may be sent is a closed list: `Check` in `internal/ftdx5000/cat.go`, and `requests` in `internal/hamlib/line.go`. Don't loosen it: no PTT, MOX, tuner, keyers, VOX or menus, by any way in.
- **COM ports:** never open, try or change one without its owner's OK for that very port. None is guessed, and it has to answer as the right radio before anything else is sent.
- RTS and DTR stay off, unless `-rts` or `-dtr` is given.
- Never give an old frequency for a new one.
- A simulated radio takes neither Commander's port nor its DDE name by itself.
- Don't stop a copy that is in use without the owner's OK, and not while anything transmits.
- This repository is public: no names, addresses, folders, port numbers or settings of anyone's station.
- Say plainly what was checked, on a radio or the simulated one, and what wasn't. American spelling.

Tests: `go vet ./... && go test -race ./...` and `GOOS=linux go vet ./...`, `GOOS=darwin go vet ./...`. GitHub runs them on all three at each push. A tag `v0.1.0` makes a draft of a release; publishing it is its owner's to do. `help/release.md` is its text.

`HELP.pdf` is printed from `help/help.html` with Edge: `msedge --headless=new --no-pdf-header-footer --print-to-pdf=HELP.pdf help/help.html`, with full paths. Print it again when what it tells changes, and look at each page. Its pictures are of a copy without a radio and of `-sim`, so that nobody's station is in them.
