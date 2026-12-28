package main

import (
	"strconv"
	"strings"

	"catbridge/internal/ftdx5000"
)

// Commander's DDE link, by which DXKeeper, SpotCollector and DXLab's other programs get the
// radio's frequency and tune it. The names are of DXLab's published sample (DXLabTest,
// 2019-02-13); which of them a program asks for was looked up in the installed DXKeeper
// 18.6.2 and SpotCollector 10.3.0.

const ddeName = "CI-V Commander"

// ddePrograms are told when the link is there, as Commander does: they look for it only once by themselves.
var ddePrograms = []string{"DXKeeper", "SpotCollector", "DXView", "WinWarbler", "PropView"}

// ddeItems gives all that can be asked, in small letters. What has no meaning here is
// there all the same: a program that misses one can take the whole link for broken.
func ddeItems(s radioState) map[string]string {
	split, transmit := "0", s.Hz
	if s.Split {
		split, transmit = "1", s.HzB
	}
	mode := dxlabModes[s.Mode]
	name := s.Name[strings.IndexByte(s.Name, ' ')+1:]
	if name == "" || name == "FTDX-5000" {
		name = "FTDX5000" // as Commander has it
	}
	return map[string]string{
		"freqdisplay": dxlabKHz(s.Hz), "altfreqdisplay": dxlabKHz(s.HzB),
		"rcvfreq": dxlabKHz(s.Hz), "xmitfreq": dxlabKHz(transmit), "radiosplit": split,
		"mode": mode, "radiomode": mode, "radioname": name, "radiomodel": name, "radiovfo": "A",
		"ddecommand": "", "syncicomflag": "0", "datamodecaption": "", "satmode": "", "satname": "",
		"bandspreadfilter": "", "bandspreadfiltersql": "", "bandspreadenabled": "0", "spotlifetime": "0",
	}
}

// ddeDo carries out a command. It has no answer; what isn't taken is shown in the window.
func (b *bridge) ddeDo(p *program, text string) {
	text = strings.TrimRight(text, "\x00")
	set, refused, err := b.ddeCommand(p, text)
	say := ""
	if err != nil {
		say = err.Error()
	}
	b.note(p, text, say, set, refused)
}

func (b *bridge) ddeCommand(p *program, text string) (set, refused bool, err error) {
	if len(text) < 3 {
		return false, true, errMessage
	}
	text = text[3:] // the number of the server that it is for
	name, arg := text, ""
	if i := strings.IndexByte(text, '<'); i >= 0 {
		name, arg = text[:i], text[i:]
	}
	name = strings.ToLower(strings.TrimSpace(name))
	do := func(command, params string) (bool, bool, error) {
		_, set, refused, err := b.dxlab(p, command, params)
		return set, refused, err
	}
	switch name {
	case "xcvrfreqmode":
		with := ddeFields(arg)
		hz, err := dxlabHz(with["xcvrfreq"])
		if err != nil {
			return true, true, err
		}
		mode := strings.ToUpper(with["xcvrmode"])
		if mode == "SSB" {
			if mode = "USB"; hz < 10_000_000 {
				mode = "LSB"
			}
		}
		if mode == "FM" && (hz < 29_000_000 || hz >= 50_000_000 && hz < 51_000_000) {
			mode = "" // SpotCollector's old table has FM from 50.300 up, and its old spots keep it
		}
		if dxlabCodes[mode] == 0 { // tuned all the same, and the mode left as it is
			return do("CmdSetFreq", ddeField("xcvrfreq", with["xcvrfreq"]))
		}
		return do("CmdSetFreqMode", ddeField("xcvrfreq", with["xcvrfreq"])+ddeField("xcvrmode", mode)+ddeField("preservesplitanddual", with["preservesplitanddual"]))
	case "split":
		return do("CmdQSXSplit", arg)
	case "xcvrsetmodecmd":
		return do("CmdSetMode", ddeField("1", ddeFields(arg)["xcvrsetmodearg"]))
	case "setspliton":
		return do("CmdSplit", ddeField("1", "on"))
	case "setsplitoff":
		return do("CmdSplit", ddeField("1", "off"))
	case "receive": // never sent to the radio
		return true, false, nil
	case "start", "test", "iconify", "activate", "resetwindows", "shutdown", "clearspots", "syncicom": // for Commander's window, or an Icom
		return false, false, nil
	}
	for _, c := range [][2]string{{"qsy", "CmdSetFreq"}, {"setrxfreq", "CmdSetFreq"}, {"settxfreq", "CmdSetTXFreq"}} {
		if khz, ok := strings.CutPrefix(name, c[0]); ok {
			return do(c[1], ddeField("xcvrfreq", strings.TrimSpace(khz)))
		}
	}
	return true, true, ftdx5000.ErrRefused // "transmit" among them
}

func ddeField(name, value string) string {
	return "<" + name + ":" + strconv.Itoa(len(value)) + ">" + value
}

func ddeFields(s string) map[string]string {
	with := map[string]string{}
	for s != "" {
		name, value, rest, ok, err := dxlabField(s)
		if !ok || err != nil {
			break
		}
		with[name], s = strings.TrimSpace(value), rest
	}
	return with
}
