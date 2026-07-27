package tui

const (
	win98Workspace       = "30"
	win98ButtonFace      = "250"
	win98ButtonLight     = "15"
	win98ButtonShadow    = "244"
	win98ButtonDark      = "236"
	win98WindowText      = "0"
	win98MutedText       = "236"
	win98ActiveTitle     = "19"
	win98ActiveTitleText = "15"
	win98Running         = "2"
	win98Warning         = "130"
	win98Error           = "88"
)

type tuiPalette struct {
	id          string
	label       string
	backdrop    string
	tabBG       string
	tabActiveBG string
	header      string
	footerBG    string
	footerFG    string
	menu        string

	runtimeBG       string
	runtimeHeader   string
	runtimeButton   string
	runtimeSelected string

	variantBG       string
	variantHeader   string
	variantButton   string
	variantSelected string

	roleBG       string
	roleHeader   string
	roleButton   string
	roleSelected string

	modelBG       string
	modelSelected string
	cliRowBG      string
	actionBG      string
	actionFG      string
}

func tuiPalettes() []tuiPalette {
	return []tuiPalette{
		{
			id:              "win98",
			label:           "Win98",
			backdrop:        win98Workspace,
			tabBG:           win98ButtonFace,
			tabActiveBG:     win98ButtonLight,
			header:          win98WindowText,
			footerBG:        win98ButtonFace,
			footerFG:        win98WindowText,
			menu:            win98ButtonShadow,
			runtimeBG:       win98ButtonFace,
			runtimeHeader:   win98WindowText,
			runtimeButton:   win98WindowText,
			runtimeSelected: win98ButtonLight,
			variantBG:       win98ButtonFace,
			variantHeader:   win98WindowText,
			variantButton:   win98WindowText,
			variantSelected: win98ButtonLight,
			roleBG:          win98ButtonFace,
			roleHeader:      win98WindowText,
			roleButton:      win98WindowText,
			roleSelected:    win98ButtonLight,
			modelBG:         win98ButtonFace,
			modelSelected:   win98ButtonLight,
			cliRowBG:        win98ButtonFace,
			actionBG:        win98ButtonLight,
			actionFG:        win98WindowText,
		},
		{
			id:              "neon",
			label:           "Neon",
			backdrop:        "234",
			tabBG:           "236",
			tabActiveBG:     "39",
			header:          "45",
			footerBG:        "17",
			footerFG:        "250",
			menu:            "39",
			runtimeBG:       "17",
			runtimeHeader:   "51",
			runtimeButton:   "80",
			runtimeSelected: "45",
			variantBG:       "53",
			variantHeader:   "219",
			variantButton:   "213",
			variantSelected: "201",
			roleBG:          "94",
			roleHeader:      "229",
			roleButton:      "222",
			roleSelected:    "214",
			modelBG:         "22",
			modelSelected:   "82",
			cliRowBG:        "22",
			actionBG:        "28",
			actionFG:        "16",
		},
		{
			id:              "amber",
			label:           "Amber",
			backdrop:        "236",
			tabBG:           "94",
			tabActiveBG:     "214",
			header:          "214",
			footerBG:        "94",
			footerFG:        "230",
			menu:            "214",
			runtimeBG:       "94",
			runtimeHeader:   "229",
			runtimeButton:   "222",
			runtimeSelected: "214",
			variantBG:       "94",
			variantHeader:   "230",
			variantButton:   "216",
			variantSelected: "208",
			roleBG:          "52",
			roleHeader:      "217",
			roleButton:      "180",
			roleSelected:    "174",
			modelBG:         "22",
			modelSelected:   "148",
			cliRowBG:        "22",
			actionBG:        "34",
			actionFG:        "16",
		},
		{
			id:              "ocean",
			label:           "Ocean",
			backdrop:        "17",
			tabBG:           "24",
			tabActiveBG:     "81",
			header:          "81",
			footerBG:        "24",
			footerFG:        "231",
			menu:            "81",
			runtimeBG:       "23",
			runtimeHeader:   "159",
			runtimeButton:   "117",
			runtimeSelected: "45",
			variantBG:       "24",
			variantHeader:   "153",
			variantButton:   "110",
			variantSelected: "75",
			roleBG:          "18",
			roleHeader:      "147",
			roleButton:      "111",
			roleSelected:    "69",
			modelBG:         "22",
			modelSelected:   "84",
			cliRowBG:        "23",
			actionBG:        "35",
			actionFG:        "16",
		},
	}
}

func visibleTuiPalettes() []tuiPalette {
	return tuiPalettes()[:1]
}
