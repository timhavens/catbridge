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

**Yaesu CAT over TCP** (`raw.go`): the radio's own language, by the closed list.

## Tried on an FTDX-5000

- About 13 to 15 answers a second at 9600 baud, with none missed in the last 1000 questions looked at.
- JTDX 2.2.160-rc10 and WSJT-X 3.2.0 improved through Commander's messages, DXKeeper 18.6.2 and SpotCollector 10.3.0 through DDE, all at once, with their settings unchanged. JTDX and WSJT-X kept keying the radio by RTS on a port of their own.
- JTDX's S-meter and power through Hamlib NET rigctl. 26.9 W by Hamlib's scale was 27.7 W on a wattmeter.
- A double-click on a spot in SpotCollector tunes the radio.
- Split, as its operator saw it on the radio.
- When JTDX or WSJT-X connects, it moves the dial 55 Hz and back, to see how finely the radio tunes.

## Not tried

- On the radio: choosing an antenna, a change of band.
- What DXKeeper puts in a QSO. Whether Commander itself writes `RcvFreq` and `XmitFreq` with the thousands' comma, as it does its display, isn't known; it is taken to be so.

## Next: other radios

Hamlib for the radio's side, so that a radio it knows can be used, with the model as a setting. To be settled:
- **Never transmitting:** a closed list of Hamlib's requests, without PTT, Morse, voice memories, the tuner and raw commands.
- **The right radio:** Hamlib trusts the model it is given, and what it sends as it opens a port differs by radio.
- **RTS and DTR:** Hamlib sets them by its own defaults, unless told otherwise.
- The FTDX-5000 keeps its own driver, as Hamlib has no way for its own CAT over TCP or its choice of antennas.
- Hamlib's license, if it is given to others with this.
