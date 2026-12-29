Shares one transceiver between JTDX, WSJT-X, DXKeeper, SpotCollector and others. It never transmits.

**New in this version**
- JTDX can keep its decoding to the filter width that CAT Bridge tells it. That was always 2400 Hz for USB, LSB and data, so JTDX could miss the signals above it. Now you can type your own width in **Settings**, or let an SDR that tells its filter, such as DeepDX, set it. If you do neither, it is still 2400 Hz.
- The window shows the width that programs are told, and where it comes from.

**Which file?**

| Your computer | File |
|---|---|
| Windows | `windows.zip` |
| Linux PC | `linux-x64.tar.gz` |
| Raspberry Pi 4 or 5 with a 64-bit system | `linux-arm64.tar.gz` |
| Mac with an M1 or later | `mac-apple-silicon.tar.gz` |
| Older Mac with Intel | `mac-intel.tar.gz` |

Unpack it and start `catbridge`. **`HELP.pdf`**, which comes with it, goes through everything step by step.

The programs aren't signed, so Windows and macOS warn at the first start. `HELP.pdf` says what to press. `SHA256SUMS.txt` has the checksums.

**Not an FTDX-5000?** `catbridge-probe`, also in the download, reads your radio for half a minute and prints what works. `HELP.pdf` says how.

**How far it was tried**
- On a radio: Windows with a Yaesu FTDX-5000 only.
- About 280 other radios, by Icom, Yaesu, Kenwood, Elecraft and more, can be chosen by way of [Hamlib](https://hamlib.github.io). None of those has been tried on a real one yet.
- Linux and macOS: the automatic tests, but no radio yet. DXKeeper and SpotCollector are Windows programs, so their link is there only.
- On Linux and macOS the system switches a port's RTS and DTR on for a moment as it opens. **Don't choose a port that also keys your radio.**

Tell how it went, good or bad, under [Issues](https://github.com/timhavens/catbridge/issues).
