# CAT Bridge

Shares one transceiver between several programs on Windows. It holds the radio's CAT port, and logging, spotting and digital-mode programs connect to it at the same time. Its window shows the radio, its meters, each program that is connected, and the traffic.

It takes the place of DXLab Commander and of virtual COM port software for programs that can connect over the network or by Commander's DDE link.

The only radio it knows so far is the **Yaesu FTDX-5000**.

**It never transmits.** What may be sent to the radio is a closed list, without PTT, the tuner or the keyers. Each program keys the radio in its own way, as before.

## Starting it

With [Go](https://go.dev) installed:

```
go build -ldflags "-H=windowsgui -s -w" -o bin/catbridge.exe ./cmd/catbridge
```

1. Close any other program that has the radio's CAT port, and Commander.
2. Start `catbridge.exe`.
3. In its window choose the radio, the COM port and the speed, and press **Use this port**.

The port is kept for the next start once the radio has answered on it. No COM port is guessed or tried.

The icon by the clock is green while the radio answers, gray without it, and red on the air. A click opens the window; a right click has **Quit**. Closing the window stops nothing.

To see it without a radio: `go run ./cmd/catbridge -sim`

## Setting up programs

| Program | Rig or radio setting | Address |
|---|---|---|
| JTDX, WSJT-X | DX Lab Suite Commander | `127.0.0.1:52002` |
| JTDX with S-meter and power | Hamlib NET rigctl | `127.0.0.1:4532` |
| DXKeeper, SpotCollector | none: they find it as they find Commander | |
| Programs with Yaesu CAT over TCP | the radio's own language | `127.0.0.1:14510` |

These are the usual ports. **Settings** in the window changes or turns off each one, and `catbridge.exe -h` lists the options for a single start. Only programs on the same PC can connect.

**Look only**, beside a program in the window, lets it read the radio without changing it.

## Also here

`cmd/ftdx5000-probe` reads the radio's frequency, mode, antennas and meters once, and prints them.

[NOTES.md](NOTES.md) has how it works, what was tried on a radio, and what is next.
