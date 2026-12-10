package base_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// A dialog with an ending part stays until its transition is over, and comes back from where it is when opened again.
func TestDialogGoesThroughItsMotion(t *testing.T) {
	var open *core.Signal[bool]
	closed := 0
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, true)
		return base.Dialog{Open: open.Get, OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) }, OnClose: func() { closed++ },
			Animation: core.ModalNone, BackdropStyle: core.Style{Background: core.RGBA(0, 0.3)}, BackdropTestID: "backdrop",
			BackdropEndingStyle: core.Style{Opacity: core.Alpha(0)}, TestID: "dialog",
			PopupStyle:  core.Style{Width: core.Pt(100), Height: core.Pt(100), Transition: core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionOpacity}},
			EndingStyle: core.Style{Opacity: core.Alpha(0)},
			Children:    []core.Node{core.Text{Content: "inside"}}}
	})
	app.Settle()
	open.Set(false)
	app.Settle()
	if got := app.Find("id:dialog").Style.Opacity; got != 0 || app.Find("id:backdrop").Style.Opacity != 0 {
		t.Fatalf("dialog opacity = %v as it goes", got)
	}
	if closed != 0 {
		t.Fatal("OnClose ran before the dialog had gone")
	}
	open.Set(true)
	app.Settle()
	app.Advance(300 * time.Millisecond)
	if !app.Exists("id:dialog") || closed != 0 {
		t.Fatal("opened again as it went, the dialog left")
	}
	open.Set(false)
	app.Advance(100 * time.Millisecond)
	if !app.Exists("id:dialog") {
		t.Fatal("the dialog left before its transition ended")
	}
	app.Advance(150 * time.Millisecond)
	if app.Exists("id:dialog") || closed != 1 {
		t.Fatalf("after its transition: shown %v, %d closes", app.Exists("id:dialog"), closed)
	}
}

func TestSheetSlidesInAndReportsAfterItsMotion(t *testing.T) {
	var log []string
	var open *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, false)
		return base.Sheet{Open: open.Get, CloseOnSwipe: true, TestID: "sheet",
			OnOpenChange:  func(o bool, r base.Reason) { log = append(log, r.String()); open.Set(o) },
			OnOpen:        func() { log = append(log, "open") },
			OnClose:       func() { log = append(log, "close") },
			OnCancel:      func() { log = append(log, "cancel") },
			BackdropStyle: core.Style{Background: core.RGBA(0, 0.3)},
			PopupStyle:    core.Style{Height: core.Pt(300)},
			Children:      []core.Node{core.Text{Content: "inside"}}}
	})
	open.Set(true)
	app.Settle()
	panel := app.Find("id:sheet")
	if got := panel.Animated.TranslateY; got != 300 {
		t.Errorf("the panel starts %v below its place, want its height", got)
	}
	if len(log) != 0 {
		t.Errorf("log = %q before the motion ended", log)
	}
	app.Advance(300 * time.Millisecond)
	if got := app.Find("id:sheet").Animated.TranslateY; got != 0 {
		t.Errorf("the panel is %v below its place after coming in", got)
	}
	if backdrop := app.Find("id:sheet").Parent.Children[0]; backdrop.Animated.Opacity != 1 {
		t.Errorf("the backdrop's opacity is %v", backdrop.Animated.Opacity)
	}
	if !slices.Equal(log, []string{"open"}) {
		t.Errorf("log = %q, want open once in", log)
	}
	// A short drag comes back; a long one closes it.
	app.Pan("id:sheet", core.Point{Y: 20}, core.Point{Y: 50})
	app.Advance(300 * time.Millisecond)
	if !app.Exists("text:inside") || len(log) != 1 {
		t.Fatalf("a short drag: log %q", log)
	}
	app.Pan("id:sheet", core.Point{Y: 60}, core.Point{Y: 120})
	if want := []string{"open", "cancel", "swipe"}; !slices.Equal(log, want) {
		t.Errorf("log = %q, want %q", log, want)
	}
	if !app.Exists("text:inside") {
		t.Error("the sheet left before its motion out")
	}
	app.Advance(250 * time.Millisecond)
	if app.Exists("text:inside") || log[len(log)-1] != "close" {
		t.Errorf("after the motion: log %q", log)
	}
}

func TestMenusArePopupsOnEveryDeviceUnlessPresentedAsSheets(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.Menu{Trigger: core.Text{Content: "More"}, Label: "More", Children: []core.Node{
			base.MenuItem{Label: "Copy", Children: []core.Node{core.Text{Content: "Copy"}}},
			base.Submenu{Label: "Share", Trigger: core.Text{Content: "Share"}, Back: core.Text{Content: "‹ Back"},
				Children: []core.Node{base.MenuItem{Label: "Mail", Children: []core.Node{core.Text{Content: "Mail"}}}}},
		}}
	}, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}))
	app.Press("label:More")
	app.Advance(300 * time.Millisecond)
	app.Press("label:Share")
	app.Advance(300 * time.Millisecond)
	if !app.Exists("text:Copy") || !app.Exists("text:Mail") || app.Exists("text:‹ Back") {
		t.Error("a phone's menu is no popup whose submenu cascades")
	}
}

func TestMenusPresentedAsSheetsShowLevels(t *testing.T) {
	var picked string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		item := func(label string) core.Node {
			return base.MenuItem{Label: label, OnSelect: func() { picked = label },
				Children: []core.Node{core.Text{Content: label}}}
		}
		return base.Menu{Trigger: core.Text{Content: "More"}, Label: "More", TestID: "menu", Presentation: base.PresentSheet,
			Children: []core.Node{
				item("Copy"),
				base.Submenu{Label: "Share", Trigger: core.Text{Content: "Share"},
					Back: core.Text{Content: "‹ Back"}, Children: []core.Node{item("Mail")}},
			}}
	})
	app.Press("label:More")
	app.Advance(300 * time.Millisecond)
	if app.Exists("text:Mail") || !app.Exists("text:Copy") {
		t.Fatal("the sheet shows more than its first level")
	}
	app.Press("label:Share")
	if app.Exists("text:Copy") || !app.Exists("text:Mail") || !app.Exists("text:‹ Back") {
		t.Fatal("the submenu does not show in place of its menu's items")
	}
	app.Back()
	if !app.Exists("text:Copy") || app.Exists("text:Mail") {
		t.Fatal("back did not return a level")
	}
	app.Press("label:Share")
	app.Press("text:‹ Back")
	app.Press("label:Share")
	app.Press("label:Mail")
	app.Advance(250 * time.Millisecond)
	if picked != "Mail" || app.Exists("text:Copy") {
		t.Errorf("picked %q, menu still shown %v", picked, app.Exists("text:Copy"))
	}
}

// A pointer's position holds fractions, and an overlay off the pixel grid
// blurs its edges.
func TestOverlaysSitOnWholePoints(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.Overlay{AnchorBounds: func() core.Bounds { return core.Bounds{Origin: core.Point{X: 40.33, Y: 60.67}} },
			Placement: core.PlaceBottom, Align: core.AlignStart,
			Children: []core.Node{core.View{TestID: "panel", Style: core.Style{Width: core.Pt(90), Height: core.Pt(70)}}}}
	}, nsgotest.Size(360, 300))
	var at core.Point
	for v := app.Find("id:panel"); v != nil; v = v.Parent {
		at.X += v.Frame.Origin.X
		at.Y += v.Frame.Origin.Y
	}
	if want := (core.Point{X: 40, Y: 61}); at != want {
		t.Errorf("the overlay is at %v, want %v", at, want)
	}
}

func TestContextMenusOpenAtThePointerOrAfterAHold(t *testing.T) {
	var reasons []string
	menu := func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			base.ContextMenu{TestID: "area", Style: core.Style{Height: core.Pt(200)},
				OnOpenChange: func(_ bool, r base.Reason) { reasons = append(reasons, r.String()) },
				PopupStyle:   core.Style{Width: core.Pt(80)},
				Children:     []core.Node{base.MenuItem{Label: "Inspect", TestID: "inspect", Style: core.Style{Height: core.Pt(20)}}}},
		}}
	}
	app := startDesktop(t, menu)
	app.RightClick("id:area")
	popup := app.Find("role:menu")
	if got := popup.Frame.Origin; got.Y != 100 {
		t.Errorf("popup at %v, want below the pointer at the area's middle", got)
	}

	phone := nsgotest.Start(t, menu)
	reasons = nil
	phone.Drag("id:area")
	phone.Advance(time.Second)
	if phone.Exists("label:Inspect") || len(reasons) != 0 {
		t.Fatalf("a tap opened the menu: %v", reasons)
	}
	// A finger moving away is no hold.
	phone.Drag("id:area", core.Point{Y: 30})
	phone.Advance(time.Second)
	if len(reasons) != 0 {
		t.Fatalf("a drag opened the menu: %v", reasons)
	}
}

func TestPopoversOnTouchScreensTakeThePressOutside(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.Popover{Trigger: core.Text{Content: "Pop"}, Label: "Pop", DefaultOpen: true,
			Children: []core.Node{core.Text{Content: "inside"}}}
	})
	root := app.Find("label:Pop").Parent
	backdrop := root.Children[1]
	if backdrop.Frame != root.Frame || len(backdrop.Children) != 1 {
		t.Fatalf("the backdrop covers %v of %v", backdrop.Frame, root.Frame)
	}
	if backdrop.Children[0].Events == 0 {
		t.Error("the backdrop takes no presses")
	}
}

func TestDesktopPopupsComeInAndGoThroughTheirPhases(t *testing.T) {
	var log []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.Popover{Trigger: core.Text{Content: "Pop"}, Label: "Pop",
			OnOpen: func() { log = append(log, "open") }, OnClose: func() { log = append(log, "close") },
			PopupClass: "transition-opacity duration-200", StartingClass: "opacity-0", EndingClass: "opacity-0",
			Children: []core.Node{core.Text{Content: "inside"}}}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}), nsgotest.ManualFrames())
	opacity := func() float32 { return app.Find("text:inside").Parent.Style.Opacity }
	app.Press("label:Pop")
	if got := opacity(); got != 0 {
		t.Errorf("the popup starts at opacity %v", got)
	}
	app.Advance(60 * time.Millisecond)
	if got := opacity(); got != 1 || !slices.Equal(log, []string{"open"}) {
		t.Errorf("past its first frame: opacity %v, log %q", got, log)
	}
	app.Press("label:Pop")
	if got := opacity(); got != 0 || len(log) != 1 {
		t.Errorf("closing: opacity %v, log %q", got, log)
	}
	app.Advance(199 * time.Millisecond)
	if !app.Exists("text:inside") {
		t.Fatal("the popup left before its transition ended")
	}
	app.Advance(time.Millisecond)
	if app.Exists("text:inside") || !slices.Equal(log, []string{"open", "close"}) {
		t.Errorf("after its transition: log %q", log)
	}
	// Opened again on its way out, it stays.
	app.Press("label:Pop")
	app.Advance(60 * time.Millisecond)
	app.Press("label:Pop")
	app.Advance(100 * time.Millisecond)
	app.Press("label:Pop")
	app.Advance(time.Second)
	if !app.Exists("text:inside") || opacity() != 1 {
		t.Error("a popup opened again on its way out left")
	}
}

func TestDesktopPopupsGoAtOnceWithReducedMotion(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.Menu{Trigger: core.Text{Content: "More"}, Label: "More",
			PopupClass: "transition-opacity duration-200", StartingClass: "opacity-0", EndingClass: "opacity-0",
			Children: []core.Node{base.MenuItem{Label: "Copy", Children: []core.Node{core.Text{Content: "Copy"}}}}}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, ReduceMotion: true}))
	app.Press("label:More")
	if got := app.Find("text:Copy").Parent.Parent.Style.Opacity; got != 1 {
		t.Errorf("the menu starts at opacity %v", got)
	}
	app.Press("label:Copy")
	if app.Exists("text:Copy") {
		t.Error("the menu stayed to go")
	}
}

func TestViewTooltipsShowOnHoverOnDesktops(t *testing.T) {
	app := startDesktop(t, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{Padding: core.All(40)}, Children: []core.Node{
			core.View{TestID: "target", Style: core.Style{Width: core.Pt(50), Height: core.Pt(20)},
				Tooltip: core.Text{Content: "a hint", TestID: "hint"}},
		}}
	})
	app.Hover("id:target")
	if app.Exists("id:hint") {
		t.Fatal("the tooltip showed at once")
	}
	app.Advance(600 * time.Millisecond)
	hint := app.Find("id:hint")
	if pe := hint.Parent.Props.PointerEvents; pe != core.PointerEventsNone {
		t.Errorf("the tooltip takes the pointer (%v)", pe)
	}
	if hint.Parent.Frame.Origin.Y+hint.Parent.Frame.Size.Height > 40 {
		t.Errorf("the tooltip at %v is not above its view", hint.Parent.Frame)
	}
	app.HoverOut()
	if app.Exists("id:hint") {
		t.Error("the tooltip stayed after the pointer left")
	}
}

func TestAlertDialogsPresentAsActionSheets(t *testing.T) {
	var chosen = "unset"
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.Button{Label: "Share", Style: core.Style{Height: core.Pt(20)}, OnPress: func(core.PressEvent) {
			base.ShowAlertDialog(cx, base.AlertDialog{Title: "Share", Presentation: base.AlertPresentActionSheet,
				Actions: []core.AlertAction{{Label: "Save"}, {Label: "Cancel", Role: core.AlertCancel}}},
				func(label string) { chosen = label })
		}}
	})
	app.Press("label:Share")
	if a := app.Alerts(); len(a) != 1 || !a[0].Sheet || !a[0].Cancelable {
		t.Fatalf("alerts %+v, want a cancelable action sheet", a)
	}
	app.Answer(-1)
	if chosen != "" {
		t.Errorf("a dismissal chose %q", chosen)
	}
}

// A press on a dialog's blank space stays in it, off the backdrop under it.
func TestDialogKeepsPressesOffItsBackdrop(t *testing.T) {
	var reasons []base.Reason
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.Dialog{Open: func() bool { return true }, OnOpenChange: func(_ bool, r base.Reason) { reasons = append(reasons, r) },
			BackdropStyle: core.Style{Background: core.RGB(0)}, BackdropTestID: "backdrop", PopupStyle: core.Style{Width: core.Pt(200), Height: core.Pt(100)}, TestID: "dialog"}
	}, nsgotest.Size(400, 300))
	app.Press("id:dialog")
	if len(reasons) != 0 {
		t.Fatalf("the press closed the dialog: %v", reasons)
	}
	app.Press("id:backdrop")
	if len(reasons) != 1 || reasons[0] != base.ReasonBackdropPress {
		t.Fatalf("reasons = %v", reasons)
	}
}

// items of a list as a phone or a desktop shows them.
func fruit() []base.SelectItem {
	return []base.SelectItem{{Value: "apple", Title: "Apple"}, {Value: "pear", Title: "Pear", Disabled: true}, {Value: "plum", Title: "Plum"}}
}

// A desktop's select opens on its keys, moves past disabled items, chooses
// with Return and gives the keyboard back to its trigger.
func TestSelectKeysOnADesktop(t *testing.T) {
	var value *string
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return base.Select{Items: fruit, OnChange: func(v *string) { value = v }, TestID: "root", Label: "Fruit", ItemClass: "focus:h-[40px]",
			Trigger: core.Text{Content: "Trigger"}}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}))
	app.Key("Tab")
	app.Key("down")
	if !app.Exists("text:Plum") {
		t.Fatal("Down did not open the list")
	}
	app.Key("down")
	app.Key("enter")
	if value == nil || *value != "plum" {
		t.Fatalf("value = %v, want plum, past the disabled pear", value)
	}
	if app.Exists("text:Plum") {
		t.Fatal("Return left the list open")
	}
}

func TestSelectPopupPlacementWithSelectedItem(t *testing.T) {
	for _, tc := range []struct {
		name      string
		placement core.Placement
	}{
		{"default", core.PlaceDefault},
		{"bottom", core.PlaceBottom},
		{"top", core.PlaceTop},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const offset = 6
			app := nsgotest.Start(t, func(*core.Scope) core.Node {
				return core.View{Style: core.Style{Padding: core.All(120), AlignItems: core.AlignStart}, Children: []core.Node{
					base.Select{Items: fruit, DefaultValue: "plum", TestID: "select",
						Placement: tc.placement, Offset: offset,
						Trigger:   core.View{Style: core.Style{Width: core.Pt(100), Height: core.Pt(30)}},
						ItemStyle: core.Style{Height: core.Pt(30)}},
				}}
			}, nsgotest.Size(400, 400))
			app.Press("id:select")

			trigger := app.Find("id:select").Bounds()
			popup := app.Find("role:listbox").Parent.Bounds()
			selected := app.Find("role:option Plum")
			if !selected.Props.Selected {
				t.Fatal("Plum is no longer selected")
			}
			row := selected.Bounds()
			switch tc.placement {
			case core.PlaceDefault:
				if row.Origin.Y+row.Size.Height/2 != trigger.Origin.Y+trigger.Size.Height/2 {
					t.Fatalf("selected row %v is not centered on trigger %v", row, trigger)
				}
			case core.PlaceBottom:
				if popup.Origin.Y != trigger.Origin.Y+trigger.Size.Height+offset {
					t.Fatalf("popup %v is not below trigger %v with offset %d", popup, trigger, offset)
				}
			case core.PlaceTop:
				if popup.Origin.Y+popup.Size.Height != trigger.Origin.Y-offset {
					t.Fatalf("popup %v is not above trigger %v with offset %d", popup, trigger, offset)
				}
			}
		})
	}
}

// A menu's trigger joins the toolbar around it, and with one of the bar's
// menus open the pointer over another moves there.
func TestMenusInAToolbar(t *testing.T) {
	item := func(text string) []core.Node {
		return []core.Node{base.MenuItem{Label: text, Children: []core.Node{core.Text{Content: text}}}}
	}
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return base.Toolbar{Children: []core.Node{
			base.Menu{Label: "File", Trigger: core.Text{Content: "FileMenu"}, Children: item("Open")},
			base.Menu{Label: "Edit", Trigger: core.Text{Content: "EditMenu"}, Children: item("Copy")},
		}}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}))
	app.Press("label:File")
	if !app.Exists("text:Open") {
		t.Fatal("the menu did not open")
	}
	app.Hover("label:Edit")
	app.Settle()
	if app.Exists("text:Open") || !app.Exists("text:Copy") {
		t.Fatal("the pointer over the other trigger did not move the menu there")
	}
}

func commandApp(t *testing.T, c base.Command) *nsgotest.App {
	t.Helper()
	c.Label = "Commands"
	c.SearchLabel = "Search"
	c.Style = core.Style{Height: core.Pt(300)}
	return nsgotest.Start(t, func(*core.Scope) core.Node { return c })
}

func TestCommandFilterNoFilterAndKeepsTheFieldWhileComposing(t *testing.T) {
	var ran []string
	var queries []string
	app := commandApp(t, base.Command{
		Items: func() []base.CommandItem {
			return []base.CommandItem{{ID: "a", Label: "Alpha"}, {ID: "b", Label: "Beta"}}
		},
		Filter: func(items []base.CommandItem, query string) []base.CommandItem {
			queries = append(queries, query)
			return items[1:]
		},
		OnSelect: func(id string) { ran = append(ran, id) }, AutoFocus: true,
	})
	if app.Exists("role:option Alpha") || !app.Exists("role:option Beta") {
		t.Fatal("Filter did not decide what shows")
	}
	app.Type("label:Search", "x")
	if queries[len(queries)-1] != "x" {
		t.Fatalf("Filter heard %v", queries)
	}
	app.Key("Enter")
	if !slices.Equal(ran, []string{"b"}) {
		t.Fatalf("ran %v", ran)
	}
	app.Compose("label:Search", "ni")
	app.Key("Escape")
	if app.Find("label:Search").Text != "x" {
		t.Fatal("Escape cleared the query under a composition")
	}
	app.Compose("label:Search", "")
	app.Key("Escape")
	if app.Find("label:Search").Text != "" {
		t.Fatal("Escape after the composition kept the query")
	}
}

func TestCommandExpandsOnSearch(t *testing.T) {
	ran := ""
	app := commandApp(t, base.Command{ExpandOnSearch: true, AutoFocus: true, Empty: core.Text{Content: "Nothing"}, OnSelect: func(id string) { ran = id },
		Items: func() []base.CommandItem { return []base.CommandItem{{ID: "a", Label: "Alpha"}} }})
	if app.Exists("role:option Alpha") || app.Exists("text:Nothing") {
		t.Fatal("rows before a query")
	}
	app.Type("label:Search", "  ")
	app.Key("Enter")
	if app.Exists("role:option Alpha") || ran != "" {
		t.Fatal("spaces are no query")
	}
	app.Type("label:Search", "al")
	if !app.Exists("role:option Alpha") {
		t.Fatal("no rows with a query")
	}
	app.Key("Enter")
	if ran != "a" {
		t.Fatalf("ran %q", ran)
	}
}

func TestCommandPendingAndError(t *testing.T) {
	var loading *core.Signal[bool]
	var failure *core.Signal[string]
	ran := ""
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		loading, failure = core.NewSignal(cx, false), core.NewSignal(cx, "")
		return base.Command{SearchLabel: "Search", AutoFocus: true, Loading: loading.Get, Error: failure.Get, OnSelect: func(id string) { ran = id },
			Pending: core.Text{Content: "Wait"}, Empty: core.Text{Content: "Nothing"},
			RenderError: func(message string) core.Node { return core.Text{Content: message} }, Style: core.Style{Height: core.Pt(300)},
			Items: func() []base.CommandItem { return []base.CommandItem{{ID: "a", Label: "Alpha"}} }}
	})
	loading.Set(true)
	app.Settle()
	if app.Exists("role:option Alpha") || !app.Exists("text:Wait") || app.Exists("text:Nothing") {
		t.Fatal("Pending does not replace the rows")
	}
	app.Key("Enter")
	if ran != "" {
		t.Fatal("chose while pending")
	}
	failure.Set("Offline")
	app.Settle()
	if !app.Exists("text:Offline") || app.Exists("text:Wait") {
		t.Fatal("the error does not win")
	}
	loading.Set(false)
	failure.Set("")
	app.Settle()
	if !app.Exists("role:option Alpha") {
		t.Fatal("the rows did not come back")
	}
}

func TestCommandSearchFieldTextFuncs(t *testing.T) {
	var placeholder, searchLabel *core.Signal[string]
	ran := ""
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		placeholder = core.NewSignal(cx, "Search commands…")
		searchLabel = core.NewSignal(cx, "Search commands")
		return base.Command{
			Label:           "Commands",
			PlaceholderFunc: placeholder.Get,
			SearchLabelFunc: searchLabel.Get,
			AutoFocus:       true,
			Style:           core.Style{Height: core.Pt(300)},
			OnSelect:        func(id string) { ran = id },
			Items: func() []base.CommandItem {
				return []base.CommandItem{{ID: "a", Label: "Alpha"}, {ID: "g", Label: "Gamma"}}
			},
		}
	})
	app.Type("role:textbox", "a")
	app.Key("down")
	before := app.Find("role:textbox")
	if before.Input.Placeholder != "Search commands…" || before.Props.Label != "Search commands" {
		t.Fatalf("initial placeholder=%q label=%q", before.Input.Placeholder, before.Props.Label)
	}
	app.Post(func() {
		placeholder.Set("Search files…")
		searchLabel.Set("Search files")
	})
	app.Settle()
	after := app.Find("role:textbox")
	if after.ID != before.ID || !after.Focused || after.Text != "a" || after.Input.Placeholder != "Search files…" || after.Props.Label != "Search files" {
		t.Fatalf("after update: id=%v/%v focus=%v text=%q placeholder=%q label=%q", after.ID, before.ID, after.Focused, after.Text, after.Input.Placeholder, after.Props.Label)
	}
	app.Key("enter")
	if ran != "g" {
		t.Fatalf("highlight did not survive update: ran %q, want g", ran)
	}
	app.Post(func() {
		placeholder.Set("")
		searchLabel.Set("")
	})
	app.Settle()
	fallback := app.Find("role:textbox")
	if fallback.ID != before.ID || fallback.Input.Placeholder != "" || fallback.Props.Label != "Commands" {
		t.Fatalf("after clearing funcs: id=%v/%v placeholder=%q label=%q", fallback.ID, before.ID, fallback.Input.Placeholder, fallback.Props.Label)
	}
}

func TestCommandInputSource(t *testing.T) {
	var open *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, true)
		return core.Show{When: open.Get, Then: func(*core.Scope) core.Node {
			return base.Command{SearchLabel: "Search", AutoFocus: true, InputSource: "abc", Items: func() []base.CommandItem { return nil }}
		}}
	})
	if app.InputSource != "abc" {
		t.Fatalf("selected %q", app.InputSource)
	}
	open.Set(false)
	app.Settle()
	if app.InputSource != "" {
		t.Fatalf("left %q", app.InputSource)
	}
}

// A palette kept mounted selects its input source each time its field
// takes the focus, and restores it each time the field loses it.
func TestKeptCommandSelectsItsInputSourceEachFocus(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			base.Command{SearchLabel: "Search", TestID: "palette", InputSource: "abc", Items: func() []base.CommandItem { return nil }},
			core.Input{TestID: "other"},
		}}
	})
	for range 2 {
		app.Focus("id:palette")
		if app.InputSource != "abc" {
			t.Fatalf("focused, selected %q", app.InputSource)
		}
		app.Focus("id:other")
		if app.InputSource != "" {
			t.Fatalf("blurred, left %q", app.InputSource)
		}
	}
}

// The keyboard moving the focus onto a view shows its tooltip at once,
// until the focus leaves or Escape is pressed; a press that focuses it
// leaves it to the pointer.
func TestTooltipsShowForTheKeyboardsFocus(t *testing.T) {
	var reasons []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{Padding: core.All(40), Gap: 8}, Children: []core.Node{
			base.Button{Label: "Plain", TestID: "plain", OnPress: func(core.PressEvent) {}, Style: core.Style{Height: core.Pt(20)},
				Tooltip: core.Text{Content: "plain hint"}},
			base.Tooltip{TestID: "trigger",
				OnOpenChange: func(open bool, r base.Reason) { reasons = append(reasons, fmt.Sprint(open, ":", r)) },
				Trigger:      base.Button{Label: "Styled", OnPress: func(core.PressEvent) {}, Style: core.Style{Height: core.Pt(20)}},
				Children:     []core.Node{core.Text{Content: "styled hint"}}},
			base.Button{Label: "Next", OnPress: func(core.PressEvent) {}, Style: core.Style{Height: core.Pt(20)}},
		}}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}))
	app.Key("tab")
	if !app.Exists("text:plain hint") {
		t.Fatal("Tab onto a view showed no tooltip\n" + app.Dump())
	}
	app.Key("tab")
	if app.Exists("text:plain hint") || !app.Exists("text:styled hint") {
		t.Fatal("the focus moving on did not move the tooltip")
	}
	app.Key("escape")
	if app.Exists("text:styled hint") {
		t.Fatal("Escape left the tooltip")
	}
	app.Key("tab")
	if app.Exists("text:styled hint") {
		t.Fatal("the focus leaving showed it again")
	}
	// A press focusing the trigger shows nothing, and the pointer's rest
	// shows it, which its leave hides.
	app.Press("label:Plain")
	app.Advance(time.Second)
	if app.Exists("text:plain hint") {
		t.Fatal("a press's focus showed the tooltip")
	}
	app.Hover("label:Styled")
	app.Advance(600 * time.Millisecond)
	app.HoverOut()
	if app.Exists("text:styled hint") {
		t.Fatal("the pointer leaving kept the tooltip")
	}
	want := []string{"true:focus", "false:cancel", "true:hover", "false:hover"}
	if !slices.Equal(reasons, want) {
		t.Errorf("reasons %v, want %v", reasons, want)
	}
}

// OnOpen comes once the popup's content is there, so its Focus moves the
// keyboard focus in.
func TestPopoverOnOpenFocusesItsContent(t *testing.T) {
	field := new(core.Ref)
	var log []string
	var open *core.Signal[bool]
	app := startDesktop(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, false)
		return base.Popover{Label: "More", Open: open.Get, OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) },
			OnOpen:   func() { log = append(log, "open"); field.Focus() },
			OnClose:  func() { log = append(log, "close") },
			Trigger:  core.Text{Content: "More"},
			Children: []core.Node{core.Input{Ref: field, TestID: "field", Style: core.Style{Width: core.Pt(80), Height: core.Pt(20)}}}}
	})
	app.Press("label:More")
	if !app.Find("id:field").Focused {
		t.Fatalf("OnOpen's Focus did not reach the content (%v)", log)
	}
	// Opened and closed in one turn, it reports neither.
	open.Set(false)
	app.Settle()
	open.Set(true)
	open.Set(false)
	app.Settle()
	if !slices.Equal(log, []string{"open", "close"}) {
		t.Errorf("log %v", log)
	}
}

// Escape closes a controlled menu the app opened itself, each time.
func TestEscapeClosesAMenuTheAppOpened(t *testing.T) {
	var open *core.Signal[bool]
	app := startDesktop(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, false)
		return core.View{Children: []core.Node{
			base.Button{Label: "Open", OnPress: func(core.PressEvent) { open.Set(true) }, Style: core.Style{Height: core.Pt(20)}},
			base.Menu{Open: open.Get, OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) }, Label: "Menu",
				Trigger:  core.Text{Content: "Menu"},
				Children: []core.Node{base.MenuItem{Label: "Copy", Children: []core.Node{core.Text{Content: "Copy"}}}}},
		}}
	})
	for round := range 3 {
		app.Press("label:Open")
		if !app.Exists("text:Copy") {
			t.Fatalf("round %d: the menu did not open", round)
		}
		app.Key("escape")
		if app.Exists("text:Copy") {
			t.Fatalf("round %d: Escape left the menu open", round)
		}
	}
}

// The focus inside a popover goes back to its trigger as it starts to
// close, before its exit ends; a press outside leaves it where it went.
func TestPopoverGivesTheFocusBackAsItCloses(t *testing.T) {
	field := new(core.Ref)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			base.Popover{Label: "More", TestID: "trigger", OnOpen: func() { field.Focus() },
				EndingStyle: core.Style{Opacity: core.Alpha(0)},
				PopupStyle:  core.Style{Transition: core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionOpacity}},
				Trigger:     core.Text{Content: "More"},
				Children:    []core.Node{core.Input{Ref: field, TestID: "field", Style: core.Style{Width: core.Pt(80), Height: core.Pt(20)}}}},
			base.Button{Label: "Other", TestID: "other", OnPress: func(core.PressEvent) {}, Style: core.Style{Height: core.Pt(20)}},
		}}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}), nsgotest.ManualFrames())
	app.Key("tab")
	app.Key("enter")
	if !app.Find("id:field").Focused {
		t.Fatal("the popover's OnOpen did not focus its field")
	}
	app.Key("escape")
	if !app.Exists("id:field") {
		t.Fatal("the popover left before its exit")
	}
	if !app.Find("id:trigger").Focused {
		t.Fatal("the focus did not go back to the trigger as the popover started to close")
	}
	app.Advance(time.Second)
	app.Key("enter")
	if !app.Find("id:field").Focused {
		t.Fatal("Return on the trigger did not open it again")
	}
	app.Press("id:other")
	if app.Find("id:trigger").Focused {
		t.Error("a press outside took the focus back to the trigger")
	}
}

// A popover's content follows its trigger in the Tab order, before what
// comes after the trigger.
func TestPopoverContentFollowsItsTriggerInTheTabOrder(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			base.Popover{Label: "More", TestID: "trigger", DefaultOpen: true, Trigger: core.Text{Content: "More"},
				Children: []core.Node{base.Button{Label: "Inside", TestID: "inside", OnPress: func(core.PressEvent) {}, Style: core.Style{Width: core.Pt(60), Height: core.Pt(20)}}}},
			base.Button{Label: "After", TestID: "after", OnPress: func(core.PressEvent) {}, Style: core.Style{Height: core.Pt(20)}},
		}}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}))
	var order []string
	for range 3 {
		app.Key("tab")
		for _, id := range []string{"trigger", "inside", "after"} {
			if app.Find("id:" + id).Focused {
				order = append(order, id)
			}
		}
	}
	if want := []string{"trigger", "inside", "after"}; !slices.Equal(order, want) {
		t.Errorf("Tab went %v, want %v", order, want)
	}
}

// A dialog shadows the page's keys: Space and Escape do not reach the page while it shows, Escape closes it, its own bindings and an OverModals one fire, and the page's come back once it closes.
func TestDialogShadowsThePagesKeys(t *testing.T) {
	var open *core.Signal[bool]
	var log []string
	add := func(s string) func() { return func() { log = append(log, s) } }
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, true)
		cx.OnKey("space", add("page space"))
		cx.OnKey("escape", add("page escape"))
		cx.OnKeyWith("f1", core.KeyOptions{OverModals: true}, add("help"))
		return core.View{Children: []core.Node{
			core.Text{Content: "Page"},
			base.Dialog{Open: open.Get, OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) }, Label: "Settings", Children: []core.Node{
				core.Func(func(cx *core.Scope) core.Node {
					cx.OnKey("enter", add("dialog enter"))
					return core.Text{Content: "In the dialog", TestID: "dialog-text"}
				}),
			}},
		}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS}))
	app.Find("id:dialog-text")
	app.Key("space")
	app.Key("enter")
	app.Key("f1")
	app.Key("escape")
	app.Settle()
	if want := []string{"dialog enter", "help"}; !slices.Equal(log, want) || open.Get() {
		t.Fatalf("with the dialog: log = %q, open %v; want %q and closed", log, open.Get(), want)
	}
	log = nil
	app.Key("space")
	app.Key("escape")
	if want := []string{"page space", "page escape"}; !slices.Equal(log, want) {
		t.Fatalf("after the dialog: log = %q, want %q", log, want)
	}
}

// A sheet's StartingStyle shows while it comes in, and its EndingStyle while it goes.
func TestSheetStartingAndEndingStyles(t *testing.T) {
	var open *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, false)
		return base.Sheet{Open: open.Get, TestID: "sheet", OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) },
			PopupStyle:    core.Style{Height: core.Pt(300)},
			StartingStyle: core.Style{Opacity: core.Alpha(0.25)},
			EndingStyle:   core.Style{Opacity: core.Alpha(0.5)},
			Children:      []core.Node{core.Text{Content: "inside"}}}
	})
	open.Set(true)
	app.Settle()
	if got := app.Find("id:sheet").Style.Opacity; got != 0.25 {
		t.Errorf("coming in, the panel's opacity is %v, want the starting style's", got)
	}
	app.Advance(300 * time.Millisecond)
	if got := app.Find("id:sheet").Style.Opacity; got != 1 {
		t.Errorf("in place, the panel's opacity is %v, want its own", got)
	}
	open.Set(false)
	app.Settle()
	if got := app.Find("id:sheet").Style.Opacity; got != 0.5 {
		t.Errorf("going, the panel's opacity is %v, want the ending style's", got)
	}
}

// TestDialogOnOpenAndOnCloseFollowPlatformReports checks that base.Dialog's OnOpen and OnClose follow EventModalShown and EventModalDismissed from the platform rather than a component-side animation timer.
func TestDialogOnOpenAndOnCloseFollowPlatformReports(t *testing.T) {
	var open *core.Signal[bool]
	var log []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, false)
		return base.Dialog{
			Open:         open.Get,
			Animation:    core.ModalSlide,
			Presentation: core.ModalPageSheet,
			OnOpenChange: func(o bool, r base.Reason) { log = append(log, r.String()); open.Set(o) },
			OnOpen:       func() { log = append(log, "open") },
			OnClose:      func() { log = append(log, "close") },
			TestID:       "dialog",
			Children:     []core.Node{core.Text{Content: "inside"}},
		}
	}, nsgotest.ManualFrames())

	// Slide entrance takes 300 ms: OnOpen waits for the platform's EventModalShown.
	open.Set(true)
	app.Settle()
	app.Advance(200 * time.Millisecond)
	if len(log) != 0 {
		t.Fatalf("OnOpen fired before slide entrance ended: %v", log)
	}
	app.Advance(100 * time.Millisecond)
	if !slices.Equal(log, []string{"open"}) {
		t.Fatalf("after slide entrance: log = %v, want [open]", log)
	}

	// Closing removes the modal; OnClose follows EventModalDismissed once.
	open.Set(false)
	app.Settle()
	if !slices.Equal(log, []string{"open", "close"}) {
		t.Fatalf("after close: log = %v, want [open close]", log)
	}

	// Closing before the entrance completes cancels EventModalShown and still reports OnClose once on dismissal.
	log = nil
	open.Set(true)
	app.Settle()
	app.Advance(100 * time.Millisecond)
	open.Set(false)
	app.Settle()
	app.Advance(300 * time.Millisecond)
	if !slices.Equal(log, []string{"close"}) {
		t.Fatalf("closed mid-entrance: log = %v, want [close]", log)
	}

	// Swipe-away on an iOS sheet reports swipe and OnClose once.
	log = nil
	open.Set(true)
	app.Settle()
	app.Advance(300 * time.Millisecond)
	app.SwipeClose("id:dialog")
	if !slices.Equal(log, []string{"open", "swipe", "close"}) {
		t.Fatalf("after swipe: log = %v, want [open swipe close]", log)
	}

	// Reduced motion turns ModalSlide into ModalFade (200 ms) on the backend, so OnOpen follows the backend's 200 ms presentation report.
	log = nil
	app.SetEnvironment(core.Environment{ReduceMotion: true})
	open.Set(true)
	app.Settle()
	app.Advance(150 * time.Millisecond)
	if len(log) != 0 {
		t.Fatalf("reduced motion OnOpen fired early: %v", log)
	}
	app.Advance(50 * time.Millisecond)
	if !slices.Equal(log, []string{"open"}) {
		t.Fatalf("reduced motion OnOpen at 200ms: log = %v, want [open]", log)
	}
}

// A combobox tells screen readers how many items match once typing pauses.
func TestComboboxAnnouncesHowManyMatch(t *testing.T) {
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return base.Combobox{Items: fruit, Label: "Fruit"}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS, ScreenReader: true}))
	app.Type("label:Fruit", "pl")
	app.Advance(time.Second)
	if n := len(app.Announced); n == 0 || app.Announced[n-1] != "2 results" {
		t.Fatalf("announced %q", app.Announced)
	}
}

// A disabled popover's trigger takes no input and opens nothing on a
// press, and still shows its tooltip.
func TestDisabledPopoverStaysClosed(t *testing.T) {
	app := startDesktop(t, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{FlexGrow: 1, AlignItems: core.AlignStart, Padding: core.All(40)}, Children: []core.Node{
			base.Popover{TestID: "pop", Trigger: core.Text{Content: "Pop"}, Disabled: func() bool { return true },
				Tooltip: core.Text{Content: "Not yet"}, Children: []core.Node{core.Text{Content: "inside"}}},
		}}
	})
	if app.Enabled("id:pop") {
		t.Fatal("the disabled trigger takes input")
	}
	app.MouseDown("id:pop", core.MouseButtonLeft)
	app.MouseUp("id:pop", core.MouseButtonLeft)
	if app.Exists("text:inside") {
		t.Fatal("a press on the disabled trigger opened it")
	}
	app.Hover("id:pop")
	app.Advance(700 * time.Millisecond)
	app.Find("text:Not yet")
}

// A submenu with a Key is the same submenu when the row holding it renders again: open, it stays open, on a desktop and in a sheet (#3362).
func TestKeyedSubmenuStaysOpenWhenItsRowRendersAgain(t *testing.T) {
	for _, sheet := range []bool{false, true} {
		t.Run(fmt.Sprintf("sheet=%v", sheet), func(t *testing.T) {
			var label *core.Signal[string]
			var picked string
			app := startDesktop(t, func(cx *core.Scope) core.Node {
				label = core.NewSignalFunc(cx, "Mode", func(string, string) bool { return false })
				presentation := base.PresentPopup
				if sheet {
					presentation = base.PresentSheet
				}
				return base.Menu{Trigger: core.Text{Content: "Config"}, Label: "Config", Presentation: presentation, Children: []core.Node{
					core.Dynamic(func(cx *core.Scope) core.Node {
						text := label.Get()
						return base.Submenu{Key: "mode", Label: text, Trigger: core.Text{Content: text}, Children: []core.Node{
							base.MenuItem{Label: "Plan", OnSelect: func() { picked = "Plan" }, Children: []core.Node{core.Text{Content: "Plan"}}},
						}}
					}),
				}}
			})
			app.Press("label:Config")
			app.Advance(300 * time.Millisecond)
			app.Press("label:Mode")
			app.Advance(300 * time.Millisecond)
			if !app.Exists("label:Plan") {
				t.Fatal("the submenu did not open")
			}
			label.Set("Mode")
			app.Advance(300 * time.Millisecond)
			if !app.Exists("label:Plan") {
				t.Fatal("rendered again with the same text, the submenu closed")
			}
			label.Set("Mode: fast")
			app.Advance(300 * time.Millisecond)
			if !app.Exists("label:Plan") {
				t.Fatal("rendered again with new text, the submenu closed")
			}
			app.Press("label:Plan")
			if picked != "Plan" {
				t.Errorf("picked %q after the row rendered again, want Plan", picked)
			}
		})
	}
}

// A desktop dropdown (Select, Combobox, DatePicker) goes through its
// StartingStyle and EndingStyle via popupMotion, and skips both under
// ReduceMotion.
func TestDesktopDropdownGoesThroughItsMotion(t *testing.T) {
	var log []string
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return base.Select{Items: fruit, Label: "Fruit", Trigger: core.Text{Content: "Trigger"},
			OnOpen:        func() { log = append(log, "open") },
			OnClose:       func() { log = append(log, "close") },
			PopupClass:    "transition-opacity duration-200",
			StartingStyle: core.Style{Opacity: core.Alpha(0)},
			EndingStyle:   core.Style{Opacity: core.Alpha(0)}}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}), nsgotest.ManualFrames())
	overlay := func() *nsgotest.View {
		for v := app.Find("text:Apple"); v != nil; v = v.Parent {
			if v.Style.Transition.Duration > 0 {
				return v
			}
		}
		t.Fatal("dropdown overlay with transition not found")
		return nil
	}
	app.Press("label:Fruit")
	if got := overlay().Style.Opacity; got != 0 {
		t.Errorf("dropdown starts at opacity %v, want 0", got)
	}
	app.Advance(60 * time.Millisecond)
	if got := overlay().Style.Opacity; got != 1 || !slices.Equal(log, []string{"open"}) {
		t.Errorf("past first frame: opacity %v, log %q", got, log)
	}
	app.Key("escape")
	if got := overlay().Style.Opacity; got != 0 || len(log) != 1 {
		t.Errorf("closing: opacity %v, log %q", got, log)
	}
	app.Advance(199 * time.Millisecond)
	if !app.Exists("text:Apple") {
		t.Fatal("dropdown left before its exit transition ended")
	}
	app.Advance(time.Millisecond)
	if app.Exists("text:Apple") || !slices.Equal(log, []string{"open", "close"}) {
		t.Errorf("after transition: exists=%v, log=%q", app.Exists("text:Apple"), log)
	}

	still := nsgotest.Start(t, func(*core.Scope) core.Node {
		return base.Select{Items: fruit, Label: "Fruit", Trigger: core.Text{Content: "Trigger"},
			PopupClass:    "transition-opacity duration-200",
			StartingStyle: core.Style{Opacity: core.Alpha(0)},
			EndingStyle:   core.Style{Opacity: core.Alpha(0)}}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS, ReduceMotion: true}))
	still.Press("label:Fruit")
	still.Key("escape")
	if still.Exists("text:Apple") {
		t.Error("dropdown stayed mounted under ReduceMotion")
	}
}

func TestSelectFocusReturnDoesNotStealAndWorksWithHardwareKeyboard(t *testing.T) {
	fruit := func() []base.SelectItem {
		return []base.SelectItem{
			{Value: "apple", Title: "Apple"},
			{Value: "banana", Title: "Banana"},
		}
	}

	t.Run("OnChange moving focus keeps focus after exit motion", func(t *testing.T) {
		nextField := new(core.Ref)
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{Children: []core.Node{
				base.Select{
					Items:       fruit,
					Label:       "Fruit",
					TestID:      "select",
					Trigger:     core.Text{Content: "Pick"},
					Searchable:  func() bool { return true },
					SearchLabel: "Filter",
					PopupStyle:  core.Style{Transition: core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionOpacity}},
					EndingStyle: core.Style{Opacity: core.Alpha(0)},
					OnChange:    func(*string) { nextField.Focus() },
					Style:       core.Style{Width: core.Pt(140), Height: core.Pt(28)},
				},
				core.Input{Ref: nextField, TestID: "next", Style: core.Style{Width: core.Pt(120), Height: core.Pt(28)}},
			}}
		}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}), nsgotest.ManualFrames())

		app.Press("id:select")
		if !app.Find("label:Filter").Focused {
			t.Fatal("search field did not take focus on open")
		}
		app.Press("text:Apple")
		if !app.Find("id:next").Focused {
			t.Fatal("next field lost focus when close started")
		}
		app.Advance(time.Second)
		if !app.Find("id:next").Focused {
			t.Fatal("Select stole focus back from next field after exit motion finished")
		}
	})

	t.Run("controlled close while another view holds focus leaves focus there", func(t *testing.T) {
		var open *core.Signal[bool]
		other := new(core.Ref)
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			open = core.NewSignal(cx, true)
			return core.View{Children: []core.Node{
				base.Select{
					Items:        fruit,
					Open:         open.Get,
					OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) },
					Label:        "Fruit",
					TestID:       "select",
					Trigger:      core.Text{Content: "Pick"},
					Searchable:   func() bool { return true },
					SearchLabel:  "Filter",
					PopupStyle:   core.Style{Transition: core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionOpacity}},
					EndingStyle:  core.Style{Opacity: core.Alpha(0)},
					Style:        core.Style{Width: core.Pt(140), Height: core.Pt(28)},
				},
				core.Input{Ref: other, TestID: "other", Style: core.Style{Width: core.Pt(120), Height: core.Pt(28)}},
			}}
		}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}), nsgotest.ManualFrames())

		app.Focus("id:other")
		if !app.Find("id:other").Focused {
			t.Fatal("other input did not take focus")
		}
		app.Post(func() { open.Set(false) })
		app.Settle()
		app.Advance(time.Second)
		if !app.Find("id:other").Focused {
			t.Fatal("closing controlled Select stole focus from other input")
		}
	})

	t.Run("Escape on non-desktop idiom with hardware keyboard returns focus before exit ends", func(t *testing.T) {
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return base.Select{
				Items:       fruit,
				Label:       "Fruit",
				TestID:      "select",
				Trigger:     core.Text{Content: "Pick"},
				Searchable:  func() bool { return true },
				SearchLabel: "Filter",
				PopupStyle:  core.Style{Transition: core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionOpacity}},
				EndingStyle: core.Style{Opacity: core.Alpha(0)},
				Style:       core.Style{Width: core.Pt(140), Height: core.Pt(28)},
			}
		}, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomTablet, HardwareKeyboard: true}), nsgotest.ManualFrames())

		app.Press("id:select")
		if !app.Find("label:Filter").Focused {
			t.Fatal("search field did not take focus on open")
		}
		app.Key("escape")
		if !app.Exists("label:Filter") {
			t.Fatal("popup unmounted before exit transition finished")
		}
		if !app.Find("id:select").Focused {
			t.Fatal("Escape did not return focus to trigger before exit motion finished")
		}
		app.Advance(time.Second)
		if !app.Find("id:select").Focused {
			t.Fatal("trigger lost focus after exit motion finished")
		}
	})
}

func TestComboboxFocusReturnAndHardwareKeyboard(t *testing.T) {
	fruit := func() []base.SelectItem {
		return []base.SelectItem{
			{Value: "apple", Title: "Apple"},
			{Value: "banana", Title: "Banana"},
		}
	}

	t.Run("OnChange moving focus keeps focus after exit motion", func(t *testing.T) {
		nextField := new(core.Ref)
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{Children: []core.Node{
				base.Combobox{
					Items:       fruit,
					Label:       "Fruit",
					DefaultOpen: true,
					PopupStyle:  core.Style{Transition: core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionOpacity}},
					EndingStyle: core.Style{Opacity: core.Alpha(0)},
					OnChange:    func([]string) { nextField.Focus() },
					Style:       core.Style{Width: core.Pt(160), Height: core.Pt(28)},
				},
				core.Input{Ref: nextField, TestID: "next", Style: core.Style{Width: core.Pt(120), Height: core.Pt(28)}},
			}}
		}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}), nsgotest.ManualFrames())

		app.Press("text:Apple")
		if !app.Find("id:next").Focused {
			t.Fatal("next field did not keep focus as Combobox closed")
		}
		app.Advance(time.Second)
		if !app.Find("id:next").Focused {
			t.Fatal("Combobox stole focus back from next field after exit motion")
		}
	})

	t.Run("controlled close while another view holds focus leaves focus there", func(t *testing.T) {
		var open *core.Signal[bool]
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			open = core.NewSignal(cx, true)
			return core.View{Children: []core.Node{
				base.Combobox{
					Items:        fruit,
					Label:        "Fruit",
					Open:         open.Get,
					OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) },
					PopupStyle:   core.Style{Transition: core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionOpacity}},
					EndingStyle:  core.Style{Opacity: core.Alpha(0)},
					Style:        core.Style{Width: core.Pt(160), Height: core.Pt(28)},
				},
				core.Input{TestID: "other", Style: core.Style{Width: core.Pt(120), Height: core.Pt(28)}},
			}}
		}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}), nsgotest.ManualFrames())

		app.Focus("id:other")
		app.Post(func() { open.Set(false) })
		app.Settle()
		app.Advance(time.Second)
		if !app.Find("id:other").Focused {
			t.Fatal("closing controlled Combobox stole focus from other input")
		}
	})

	t.Run("non-desktop idiom with hardware keyboard does not open on focus and trigger focuses field", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			env  core.Environment
		}{
			{"iPad with hardware keyboard", core.Environment{OS: core.OSIOS, Idiom: core.IdiomTablet, HardwareKeyboard: true}},
			{"iOS on Mac idiom", core.Environment{OS: core.OSIOS, Idiom: core.IdiomMac}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
					return core.View{Children: []core.Node{
						base.Combobox{
							Items:         fruit,
							Label:         "Fruit",
							TriggerButton: core.Text{Content: "v", TestID: "combo-trigger"},
							Style:         core.Style{Width: core.Pt(160), Height: core.Pt(28)},
						},
						core.Input{TestID: "other", Style: core.Style{Width: core.Pt(120), Height: core.Pt(28)}},
					}}
				}, nsgotest.Environment(tc.env))

				app.Focus("label:Fruit")
				if !app.Find("label:Fruit").Focused {
					t.Fatal("focusing Combobox input did not focus it")
				}
				if app.Exists("text:Apple") {
					t.Fatal("focusing Combobox opened its list with a hardware keyboard")
				}

				app.Focus("id:other")
				app.Press("id:combo-trigger")
				if !app.Find("label:Fruit").Focused {
					t.Fatal("pressing Combobox trigger button did not focus the input with a hardware keyboard")
				}
			})
		}

		// Without a hardware keyboard, focusing opens the list and trigger leaves focus alone.
		touchApp := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{Children: []core.Node{
				base.Combobox{
					Items:         fruit,
					Label:         "Fruit",
					TriggerButton: core.Text{Content: "v", TestID: "combo-trigger"},
					Style:         core.Style{Width: core.Pt(160), Height: core.Pt(28)},
				},
				core.Input{TestID: "other", Style: core.Style{Width: core.Pt(120), Height: core.Pt(28)}},
			}}
		}, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomTablet}))
		touchApp.Focus("label:Fruit")
		if !touchApp.Exists("text:Apple") {
			t.Fatal("focusing Combobox without a hardware keyboard did not open its list")
		}
		touchApp.Focus("id:other")
		touchApp.Press("id:combo-trigger")
		if touchApp.Find("label:Fruit").Focused {
			t.Fatal("pressing Combobox trigger without a hardware keyboard unexpectedly focused the input")
		}
	})
}

func TestDatePickerFocusReturnDoesNotSteal(t *testing.T) {
	day := base.NewDate(2026, 6, 15, base.TimeOfDay{})

	t.Run("OnChange moving focus keeps focus after exit motion", func(t *testing.T) {
		nextField := new(core.Ref)
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{Children: []core.Node{
				base.DatePicker{
					DefaultValue: base.DateValue{Start: day},
					DefaultOpen:  true,
					Label:        "Date",
					TestID:       "picker",
					Trigger:      core.Text{Content: "2026-06-15"},
					PopupStyle:   core.Style{Transition: core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionOpacity}},
					EndingStyle:  core.Style{Opacity: core.Alpha(0)},
					OnChange:     func(base.DateValue) { nextField.Focus() },
					Style:        core.Style{Width: core.Pt(160), Height: core.Pt(28)},
				},
				core.Input{Ref: nextField, TestID: "next", Style: core.Style{Width: core.Pt(120), Height: core.Pt(28)}},
			}}
		}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}), nsgotest.ManualFrames())

		app.Press("text:16")
		if !app.Find("id:next").Focused {
			t.Fatal("next field did not keep focus as DatePicker closed")
		}
		app.Advance(time.Second)
		if !app.Find("id:next").Focused {
			t.Fatal("DatePicker stole focus back from next field after exit motion")
		}
	})

	t.Run("controlled close while another view holds focus leaves focus there", func(t *testing.T) {
		var open *core.Signal[bool]
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			open = core.NewSignal(cx, true)
			return core.View{Children: []core.Node{
				base.DatePicker{
					DefaultValue: base.DateValue{Start: day},
					Open:         open.Get,
					OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) },
					Label:        "Date",
					TestID:       "picker",
					Trigger:      core.Text{Content: "2026-06-15"},
					PopupStyle:   core.Style{Transition: core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionOpacity}},
					EndingStyle:  core.Style{Opacity: core.Alpha(0)},
					Style:        core.Style{Width: core.Pt(160), Height: core.Pt(28)},
				},
				core.Input{TestID: "other", Style: core.Style{Width: core.Pt(120), Height: core.Pt(28)}},
			}}
		}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}), nsgotest.ManualFrames())

		app.Focus("id:other")
		app.Post(func() { open.Set(false) })
		app.Settle()
		app.Advance(time.Second)
		if !app.Find("id:other").Focused {
			t.Fatal("closing controlled DatePicker stole focus from other input")
		}
	})
}
