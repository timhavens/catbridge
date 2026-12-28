# CAT Bridge

Shares one transceiver between several programs on one computer. It holds the radio's CAT port, and logging, spotting and digital-mode programs connect to it at the same time. Its window shows the radio, its meters, each program that is connected, and the traffic.

It takes the place of DXLab Commander and of virtual COM port software for programs that can connect over the network or by Commander's DDE link.

It has its own driver for the **Yaesu FTDX-5000**, which is the only radio it has been used with. About 300 others, by Icom, Kenwood, Yaesu, Elecraft and more, are reached through [Hamlib](https://hamlib.github.io). **None of those has been tried yet**, only Hamlib's own simulated radio.

**It never transmits.** What may be sent to the radio is a closed list, without PTT, the tuner or the keyers. Each program keys the radio in its own way, as before.

**New here?** Download it from [Releases](https://github.com/timhavens/catbridge/releases) and read [HELP.pdf](HELP.pdf). It goes through everything step by step: starting it, connecting the radio, setting up JTDX, WSJT-X and DXKeeper, and what to do when something is wrong.

It runs on Windows, Linux and macOS, 64-bit. **It has been used with a radio on Windows only**; on the other two it has passed its automatic tests. They have no icon by the clock and no DDE link, as DXKeeper and SpotCollector are Windows programs.

## Building it

With [Go](https://go.dev/dl/) and [Git](https://git-scm.com/downloads):

```
git clone https://github.com/timhavens/catbridge.git
cd catbridge
```

On Windows, in PowerShell: `go build -ldflags "-H=windowsgui -s -w" -o bin\catbridge.exe .\cmd\catbridge`

On Linux and macOS: `go build -o bin/catbridge ./cmd/catbridge`

The program is then in `bin` and needs neither Go nor Git. It keeps its settings in `catbridge.json` beside it.

`go run ./cmd/release` builds and packs it for every system into `dist`. A tag such as `v0.1.0` has GitHub do that, once the tests passed on all three, and make a draft of a release.

## Starting it

1. Close any other program that has the radio's CAT port, and Commander.
2. Start `catbridge.exe`, or `./catbridge` in a terminal.
3. In its window choose the radio, its port and the speed, and press **Connect**. The window says where to find each.

The port is kept for the next start once the radio has answered on it. No COM port is guessed or tried.

The other radios need Hamlib on the PC. CAT Bridge looks for `rigctl.exe` in a folder `hamlib` beside it, on the path, and in `hamlib*`, `WSJT*` and `JTDX*` folders under Program Files and the system drive, as WSJT-X and JTDX come with it. `"hamlib"` in `catbridge.json` names another. Some radios, many Kenwoods among them, wait for RTS: start CAT Bridge with `-rts` for those, but never on a port that keys the radio by RTS.

**On Linux and macOS never choose a port that also keys the radio.** The system raises RTS and DTR for a moment as a port opens, before any program can switch them off.

On Windows the icon by the clock is green while the radio answers, gray without it, and red on the air. A click opens the window; a right click has **Quit**. Closing the window stops nothing. On Linux and macOS **Quit** is in the window.

To see it without a radio: `go run ./cmd/catbridge -sim`, or `-dummy` for Hamlib's simulated one

## Setting up programs

| Program | Rig or radio setting | Address |
|---|---|---|
| JTDX, WSJT-X | DX Lab Suite Commander | `127.0.0.1:52002` |
| JTDX with S-meter and power | Hamlib NET rigctl | `127.0.0.1:4532` |
| DXKeeper, SpotCollector | none: they find it as they find Commander | |
| Programs with Yaesu CAT over TCP | the radio's own language | `127.0.0.1:14510` |

These are the usual ports. **Settings** in the window changes or turns off each one, and `catbridge.exe -h` lists the options for a single start. Only programs on the same PC can connect.

**About** has the version, and the window always shows the time and the commit it was built from, so that a screenshot tells both. For that it has to be built in its git folder.

**Look only**, beside a program in the window, lets it read the radio without changing it.

## Also here

`cmd/ftdx5000-probe` reads the radio's frequency, mode, antennas and meters once, and prints them.

[NOTES.md](NOTES.md) has how it works, what was tried on a radio, and what is next.

## License

[MIT](LICENSE): use it, change it and pass it on, as long as the license stays with it. There is no warranty.
