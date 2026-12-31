# Notes

State of 2026-12-28.

## How it works

- One owner of the radio's line. Programs' questions go one at a time, with the meters read in between. A program that reads nothing holds up nobody else.
- **Never transmitting:** what may be sent is a closed list (`Check` in `internal/ftdx5000/cat.go`), by every way in. MOX, the tuner's start, the keyers, VOX and the menus aren't on it.
- **The right radio:** the first thing sent is `ID;`. If no FTDX-5000 answers, the port is closed and left alone until **Try again**. A radio that did answer and falls silent is waited for.
- RTS and DTR stay off, as they key the radio on some ports. `-rts` is for a CAT port with the radio's menu 034 on.
- **No old answers:** when the radio is silent, programs get nothing, as a log or a transmission can hang on it.

## The ways in

**Hamlib NET rigctl:** frequency, mode, split, S-meter, and power, SWR and ALC while transmitting.
- The description a program gets as it connects has no `ptt_type`. With one, Hamlib's network client takes it in place of the program's own PTT setting, and JTDX's RTS keying stopped.
- `get_lock_mode` is answered as Hamlib's own server does. Refused, a client that sets a mode waited forever: JTDX or WSJT-X with **Mode** on USB or Data/Pkt would have (found 2026-12-28).
- **The receive filter** (`cmd/catbridge/width.go`): Hamlib's programs are told 2400 Hz for a sideband, unless another width is typed in the settings or an SDR tells its own. With 2400 JTDX, set to use the radio's bandwidth, decoded next to nothing above that; with 4000 it decodes up to 3075 Hz, as WSJT-X does on the same audio (2026-12-29).
- An SDR tells it on Commander's port: `<command:16>CmdReceiverWidth<parameters:9><1:4>4000`, and gets `<CmdReceiverWidth:4>4000` back. It holds for 15 s, so it is to be sent again before that. Commander itself has no such message.
- S-units, watts and SWR go by Hamlib's scales for this radio, so the window says "about".
- An SWR of 0 from the radio means that it has no reading. It is given as none.

**DXLab Commander's messages over TCP** (`dxlab.go`), from its published list of 2019-07-11: frequency, mode, split, the transmit frequency, whether it transmits, and `xcvrcommand` by the closed list. Not taken: `CmdTX`, `cwchars`, command sequences and `CmdSyncIcom`.
- Commander's messages have no meters, so JTDX has none with that setting.
- It won't start beside Commander. Windows would let both listen, and programs would silently go to this one.

**Commander's DDE link** (`dde.go`), for DXKeeper, SpotCollector and DXLab's other programs. The names are those of DXLab's published sample, DXLabTest.
- Programs that already run are told when the link begins, as Commander does. After 3 s without the radio the link is ended, so that no old frequency gets into a log.
- An unknown mode tunes and leaves the mode. So does FM below 29 MHz and from 50 to 51 MHz: spots saved with an old band table have FM among FT8.
- A refused command is shown in the window. The program isn't told, as it would hang up.
- Not offered with `-sim`, as a simulated frequency has no place in a log.

**Yaesu CAT over TCP** (`raw.go`): an FTDX-5000's language, by the closed list. Any other radio looks like an FTDX-5000 there.

**Null CAT** (`nullcat.go`, 2026-12-31), for programs that only listen, such as WSJT-X on MSK144: they have the frequency of the receiver that they hear, and no transceiver is taken up or tuned. It is a made-up radio at the end of a line of its own, so both ways in work as for a real one.
- The receiver tells it on Commander's port, several times a second: `CmdNullCAT` with `id` (1 to 99), `name`, `xcvrfreq`, `xcvrmode` by Hamlib's names, `width` and `done`. The answer is the null CAT's Commander port (26100 and its number), its Hamlib port (26300 and its number), and the number and frequency of what a program last wished, 0 with none; or `!` and why not.
- Where a program tunes is only a wish. The receiver goes there or not, and gives its number back in `done`. The program waits up to 0.6 s for that, and then has where the receiver really is. Its mode is the receiver's.
- It never says that it transmits, and has no split, meters or antennas. Silent for 3 s, it answers nothing; for a minute, its ports close.
- It isn't offered by Commander's DDE link, which has room for one transceiver.
- **HDSDR, with a receiver's I/Q** (`hrd.go`, 2026-12-31): HDSDR has no network CAT, but it is a DDE client of Ham Radio Deluxe. With `<dde:1>1` in the receiver's message that null CAT's frequency is given under Ham Radio Deluxe's name, `HRD_RADIO_000`, topic `HRD_CAT`, on Windows. It has room for one: the lowest number with that, for as long as it is there. Of HDSDR's commands (`freq`, `mode`, `butn tx`) only the frequency is taken. While it is being tuned it isn't told of the steps on the way, and after that it has the receiver's frequency once more, as a locked receiver stayed where it was. The names are from HDSDR 2.81a's program file. Tried with it (2026-12-31): the frequency goes both ways, with its sync type LO. The window can switch it off (`no_hdsdr_dde` in the settings). After its four numbers the answer to `CmdNullCAT` has `off`, `on` or `taken` (another one has it), and then the programs that use it, for the receiver to show.
- **A transceiver on the same ports** (`through.go`): with `through` in that message, programs there have a real transceiver for as long as it is said. `own` is this CAT Bridge's, `127.0.0.1:` and a port is the Yaesu way in of another CAT Bridge on this computer. So a program keeps its settings when a transceiver comes to it and goes again. The null CAT's closed list holds there too, which is the narrower one, and then the transceiver's.
- `CmdBridge` gives this one's Commander, Hamlib and Yaesu ports. Commander itself has no such message.
- Tried by the automatic tests only.

**Relay** (`relay.go`, 2026-12-31), off at first: the null CATs of one CAT Bridge, given to one on another computer. There they are null CATs too, with 50 added to the number, and every way in works as here.
- Only a frequency goes back. A null CAT that leads to a transceiver isn't given, nor one that came by a relay, and the messages have no words for transmitting. Don't loosen it.
- TLS 1.3 with a certificate that it makes itself. A key has that certificate's SHA-256 and a secret of 24 random bytes, so the far end knows this one before it sends the secret. Here only the secret's hash is kept. Up to 8 at once, and 5 s to give a key.
- One line of JSON each way, ten times a second. Silent for 5 s, the connection ends. The far null CATs then answer nothing after 3 s, never the last frequency. A program's wish waits up to 2.5 s there, for the way there and back.
- Its settings are in a file of their own beside the others, `-relay.json`, as that has the keys.
- Tried with two CAT Bridges on one computer and a made-up receiver, not between two computers.

**COM ports as a way in** (`comway.go`, 2026-12-31): the Yaesu way in on a COM port, for a program at the other end of a virtual pair. It has the transceiver by the closed list, or a null CAT. None is guessed, the radio's own is refused, and RTS and DTR stay off. It is opened again every 5 s when it is lost. Tried by the automatic tests only, not with a real pair.

**Several transceivers:** each has a CAT Bridge of its own, with settings and ports of its own, such as `catbridge -settings second.json -http 8198 -commander 52102 -hamlib 4632 -yaesu 14610 -dde=false`. The DDE link has room for one.

## Tried on an FTDX-5000

- About 13 to 15 answers a second at 9600 baud, with none missed in the last 1000 questions looked at.
- JTDX 2.2.160-rc10 and WSJT-X 3.2.0 improved through Commander's messages, DXKeeper 18.6.2 and SpotCollector 10.3.0 through DDE, all at once, with their settings unchanged. JTDX and WSJT-X kept keying the radio by RTS on a port of their own.
- JTDX's S-meter and power through Hamlib NET rigctl. 26.9 W by Hamlib's scale was 27.7 W on a wattmeter.
- A double-click on a spot in SpotCollector tunes the radio.
- Split, as its operator saw it on the radio.
- When JTDX or WSJT-X connects, it moves the dial 55 Hz and back, to see how finely the radio tunes.

## Linux and macOS

Since 2026-12-28, from the same source.
- The port is set up by the system's own calls (`internal/serial/serial_unix.go`), 8 data and 2 stop bits, no handshake, and shut to other programs while it is open.
- **RTS and DTR** rise as the system opens a port, before a program can say otherwise. They are switched off right after. For how long they were on wasn't measured.
- Hamlib's `rigctl` opens the port itself there, so what keeps two programs off one port is up to it.
- Tried on Linux: a made-up port with the simulated FTDX-5000 at its other end, tuned through Hamlib NET rigctl; the names of the programs; Quit. No radio, and no real serial port.
- macOS: by the automatic tests only (`.github/workflows/build.yml`).
- 32-bit systems are left out: frequencies above 2147 MHz don't fit there.

## Not tried

- On the radio: choosing an antenna, a change of band.
- What DXKeeper puts in a QSO. Whether Commander itself writes `RcvFreq` and `XmitFreq` with the thousands' comma, as it does its display, isn't known; it is taken to be so.

## Other radios, by Hamlib

Built on 2026-12-28 (`internal/hamlib`), and tried with Hamlib's own simulated radio only, no real one.
- The driver has any radio answer as an FTDX-5000 does, so that the rest of the program needs one language only. From 100 MHz up frequencies have more than its 8 digits.
- It runs Hamlib's `rigctl` and talks to it over a pipe. `rigctld` would open a network port, by which any program on the PC could transmit.
- After each request it asks `rigctl` for `\chk_vfo`, which the radio hears nothing of, and that answer marks the end of the one before. The prompt can't: Homebrew's `rigctl` is made with libedit, which writes none to another program (seen on GitHub's Mac, 2026-12-28).
- **Never transmitting:** what Hamlib is asked is a closed list too (`requests` in `line.go`): frequency, mode, split and four meters. It has no PTT, tuner, Morse, voice memories, power switch or raw commands. A test keeps every other request out.
- **The right radio:** Hamlib trusts the model it is given. It is taken for right once it gives a frequency; until then it is asked once and left alone. What Hamlib itself sends as it opens a port differs by radio, and on a wrong model or port that isn't checked.
- RTS and DTR are told to stay off, and handshake with them. Whether they rise for a moment as Hamlib opens the port isn't checked. `-rts` and `-dtr` switch them on.
- **Split:** where it sends is given to Hamlib right after split goes on, not before, as it can take it for the dial until then. If that fails, split is switched off again.
- Some radios have to switch to their other VFO and back to tell where they would send. Those are never asked: it is known only once a program has set it.
- A radio that doesn't tell when it transmits (`Can get PTT` in Hamlib) gives programs no answer to that, rather than "no", and the window says so.
- Watts, SWR and S-meter are as Hamlib gives them. Antennas aren't read or chosen.
- Hamlib isn't given along with this. Its license is LGPL for the library and GPL for `rigctl`.

To be tried first with a real one: any that is at hand, with its COM port confirmed. `catbridge-probe` (`cmd/catbridge-probe`) is for that: it reads by the same drivers and closed lists, only asks, and tells what the radio doesn't give. Tried with Hamlib's simulated radio (2026-12-28).
