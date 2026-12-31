# CAT Bridge

Shares one transceiver between several programs on one computer. It works with the Yaesu FTDX-5000 directly, and is made for about 280 other radios by Icom, Yaesu, Kenwood, Elecraft, Ten-Tec, Xiegu and more, through [Hamlib](https://hamlib.github.io).

It holds the radio's CAT port, and logging, spotting and digital-mode programs connect to it at the same time. Its window shows the radio, its meters, each program that is connected, and the traffic.

It takes the place of DXLab Commander and of virtual COM port software for programs that can connect over the network or by Commander's DDE link.

**It never transmits.** What may be sent to the radio is a closed list, without PTT, the tuner or the keyers. Each program keys the radio in its own way, as before.

**New here?** Download it from [Releases](https://github.com/timhavens/catbridge/releases) and read [HELP.pdf](HELP.pdf). It goes through everything step by step: starting it, connecting the radio, setting up JTDX, WSJT-X and DXKeeper, and what to do when something is wrong.

It runs on Windows, Linux and macOS, 64-bit. **It has been used with a radio on Windows only**; on the other two it has passed its automatic tests. They have no icon by the clock and no DDE link, as DXKeeper and SpotCollector are Windows programs.

## Which radios

| Radio | How | Tried |
|---|---|---|
| Yaesu FTDX-5000 | CAT Bridge's own driver | Yes, on the air |
| About 280 others, such as the Icom IC-7300, Yaesu FT-991 and Kenwood TS-590S | Hamlib, version 4.7.2 here; another version can have more or fewer | **Not yet on a real one**, only on Hamlib's simulated radio |

Choose yours by maker and model under **Settings**. Hamlib comes with WSJT-X and JTDX; without it the list has only the FTDX-5000. If you try another radio, please tell how it went, good or bad, under [Issues](https://github.com/timhavens/catbridge/issues).

What to expect with the others:
- Frequency, mode and split can be read and set, and the S-meter, power, SWR and ALC read, as far as Hamlib can do each with that radio. Antennas aren't read or chosen.
- Only radios with a serial CAT port, which a USB cable to the radio often is too. Those that Hamlib reaches over the network or straight by USB, FlexRadio's among them, are in the list but can't be used.
- About half of them don't tell Hamlib when they transmit. The window then says so, and shows no power.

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

Every radio but the FTDX-5000 needs Hamlib's `rigctl`. CAT Bridge looks for it in a folder `hamlib` beside it and on the path, and then:
- **Windows:** in `hamlib*`, `WSJT*` and `JTDX*` folders under Program Files and the system drive.
- **Linux:** where `sudo apt install libhamlib-utils` puts it.
- **macOS:** where `brew install hamlib` puts it, and in the WSJT-X and JTDX apps.

`"hamlib"` in `catbridge.json` names another. Some radios, many Kenwoods among them, wait for RTS: start CAT Bridge with `-rts` for those, but never on a port that keys the radio by RTS.

**On Linux and macOS never choose a port that also keys the radio.** The system raises RTS and DTR for a moment as a port opens, before any program can switch them off.

On Windows the icon by the clock is green while the radio answers, gray without it, and red on the air. A click opens the window; a right click has **Quit**. Closing the window stops nothing. On Linux and macOS **Quit** is in the window.

To see it without a radio: `go run ./cmd/catbridge -sim`, or `-dummy` for Hamlib's simulated one

## Setting up programs

| Program | Rig or radio setting | Address |
|---|---|---|
| JTDX, WSJT-X | DX Lab Suite Commander | `127.0.0.1:52002` |
| JTDX, WSJT-X with S-meter and power | Hamlib NET rigctl | `127.0.0.1:4532` |
| DXKeeper, SpotCollector | none: they find it as they find Commander | |
| Programs with Yaesu CAT over TCP | Yaesu FTDX-5000, whatever your radio is | `127.0.0.1:14510` |

These are the usual ports. **Settings** in the window changes or turns off each one, and `catbridge.exe -h` lists the options for a single start. Only programs on the same PC can connect.

Programs set to Hamlib NET rigctl are also told how wide the receive filter is, and the window shows it. JTDX can keep its decoding to that width. For USB, LSB and data it comes from the SDR that the programs hear, if that tells it, as DeepDX's slice does; else it is what you type in **Settings**, and else 2400 Hz. **Use the SDR's values** there switches the first one off. The radio's own filter isn't read.

**About** has the version, and the window always shows the time and the commit it was built from, so that a screenshot tells both. For that it has to be built in its git folder.

**Without a transceiver:** a receiver that supports it, such as DeepDX, can give each program that only listens a CAT of its own, with the receiver's frequency and no radio behind it. The window then lists the address to put into the program, under **Without a transceiver**.

**HDSDR** has no address to put in. If the receiver sends it I/Q and says so, as DeepDX does, HDSDR gets its LO frequency by DDE, on Windows: in HDSDR press F7, choose **DDE to HDSDR**, the format **HRD** and the sync type **LO**. With **LO (keep Tune)** HDSDR follows the receiver, and doesn't tune it. Tuning the LO in HDSDR tunes the receiver. This has room for one HDSDR, and none while Ham Radio Deluxe itself runs. The window says under **DDE** whether it is on or in use, and **DDE, for HDSDR** there and in **Settings** switches it off.

**Relay to another computer**, in **Settings** and off at first, gives those receivers to a CAT Bridge on another computer. Programs there have the frequency and can change it, by the same ways as here. It never gives a transceiver, and nobody can transmit by it. The sound or I/Q needs a way of its own.

1. Here, tick **Other computers may connect**, and make a key for the other computer. It is shown once. Windows may ask whether to let CAT Bridge through its firewall.
2. There, put this computer's address and that key under **Receivers from another computer**, and press Connect.

It is encrypted, each computer has its own key, and **Remove** ends one at once. From outside your home network the port, usually 7640, has to be reachable, by a VPN or your router's port forwarding.

**COM ports for programs**, in **Settings**, are for a program that knows no other way. Virtual COM port software makes two ports that are joined: the program has one, set to a Yaesu FTDX-5000, and CAT Bridge the other. It opens only the ports that you add there. Never add one that a radio or another device is on. HDSDR's own COM port setting isn't this: there HDSDR plays the radio.

**Look only**, beside a program in the window, lets it read the radio without changing it.

## Trying a radio

`catbridge-probe`, which comes with the downloads, reads one radio for half a minute and prints what it gets: frequency, mode, split, whether it transmits, S-meter, power, SWR and ALC, and which of these it doesn't give. It only asks, and never transmits. Close CAT Bridge first, open PowerShell or a terminal in its folder, and type:

```
./catbridge-probe -list -radio icom
./catbridge-probe -radio "IC-7300" -port COM3 -baud 19200
```

Use your own radio, port and speed. What it prints is good to paste into an [issue](https://github.com/timhavens/catbridge/issues). `-dummy` shows it without a radio. To build it, use `./cmd/catbridge-probe` in place of `./cmd/catbridge`, on Windows without `-H=windowsgui`.

## More

[NOTES.md](NOTES.md) has how it works, what was tried on a radio, and what is next.

## License

[MIT](LICENSE): use it, change it and pass it on, as long as the license stays with it. There is no warranty.
