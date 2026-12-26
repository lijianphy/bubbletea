package tea

import (
	"bytes"
	"fmt"
	"image/color"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestCursedRendererEnablesUnicodeModeForGraphemeWidth(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	r := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 10, 3)
	r.start()
	r.setWidthMethod(ansi.GraphemeWidth)
	r.render(NewView("hello"))
	if _, err := r.flush(false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), ansi.SetModeUnicodeCore) {
		t.Fatalf("grapheme rendering did not enable Unicode mode; output %q", out.String())
	}
}

func TestCursedRendererWcWidthDoesNotEnableUnicodeMode(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	r := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 10, 3)
	r.start()
	r.setWidthMethod(ansi.WcWidth)
	r.render(NewView("hello"))
	if _, err := r.flush(false); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := r.close(); err != nil {
		t.Fatal(err)
	}
	if got := strings.Contains(out.String(), ansi.ResetModeUnicodeCore); got != false {
		t.Fatalf("close reset Unicode mode = %v, want false; output %q", got, out.String())
	}

	// Discard shutdown output so only the resume sequence can satisfy the assertion.
	out.Reset()
	r.start()
	if _, err := r.flush(false); err != nil {
		t.Fatal(err)
	}
	if got := strings.Contains(out.String(), ansi.SetModeUnicodeCore); got != false {
		t.Fatalf("resume enabled Unicode mode = %v, want false; output %q", got, out.String())
	}
}

func TestCursedRendererResumeRestoresUnicodeMode(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	r := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 10, 3)
	r.start()
	r.setWidthMethod(ansi.GraphemeWidth)
	r.render(NewView("hello"))
	if _, err := r.flush(false); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := r.close(); err != nil {
		t.Fatal(err)
	}
	if got := strings.Contains(out.String(), ansi.ResetModeUnicodeCore); got != true {
		t.Fatalf("close reset Unicode mode = %v, want true; output %q", got, out.String())
	}

	// Discard shutdown output so only the resume sequence can satisfy the assertion.
	out.Reset()
	r.start()
	if _, err := r.flush(false); err != nil {
		t.Fatal(err)
	}
	if got := strings.Contains(out.String(), ansi.SetModeUnicodeCore); got != true {
		t.Fatalf("resume enabled Unicode mode = %v, want true; output %q", got, out.String())
	}
}

func TestCursedRendererSkipsUnchangedView(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	r := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 4, 3)
	r.start()
	r.render(NewView("hello"))
	if _, err := r.flush(false); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if drawn, err := r.flush(false); err != nil || drawn || out.Len() != 0 {
		t.Fatalf("unchanged view: drawn=%v, err=%v, output=%q", drawn, err, out.String())
	}
}

func TestCursedRendererDrawsChangedEmptyAndTallViews(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name          string
		before, after View
	}{
		{"empty inline becomes nonempty", View{}, NewView("new")},
		{"empty alt screen becomes nonempty", View{AltScreen: true}, View{Content: "new", AltScreen: true}},
		{"tall inline changes visible rows", NewView("a\nb\nc\nd\ne"), NewView("a\nb\nx\ny\nz")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			r := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 4, 3)
			r.start()
			r.render(tt.before)
			if _, err := r.flush(false); err != nil {
				t.Fatal(err)
			}
			out.Reset()
			r.render(tt.after)
			if drawn, err := r.flush(false); err != nil || !drawn || out.Len() == 0 {
				t.Fatalf("changed view: drawn=%v, err=%v, output=%q", drawn, err, out.String())
			}
		})
	}
}

func TestCursedRendererSkipsUnchangedEmptyAndTallViews(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		view View
	}{
		{"empty inline", View{}},
		{"empty alt screen", View{AltScreen: true}},
		{"tall inline", NewView("a\nb\nc\nd\ne\nf\ng")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			r := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 4, 3)
			r.start()
			r.render(tt.view)
			if _, err := r.flush(false); err != nil {
				t.Fatal(err)
			}
			// Measure only the second flush, after the initial frame is drawn.
			out.Reset()
			if drawn, err := r.flush(false); err != nil || drawn || out.Len() != 0 {
				t.Fatalf("unchanged view: drawn=%v, err=%v, output=%q", drawn, err, out.String())
			}
		})
	}
}

type mouseRaceModel struct {
	i int
}

func (m *mouseRaceModel) Init() Cmd { return nil }

func (m *mouseRaceModel) Update(msg Msg) (Model, Cmd) {
	switch msg.(type) {
	case MouseClickMsg, MouseMotionMsg, MouseWheelMsg:
		m.i++
	}
	return m, nil
}

func (m *mouseRaceModel) View() View {
	return View{
		Content:   fmt.Sprintf("tick-%d\n", m.i),
		MouseMode: MouseModeCellMotion,
	}
}

// Fixes: https://github.com/charmbracelet/bubbletea/issues/1690
func TestCursedRenderer_mouseVsFlush(t *testing.T) {
	t.Parallel()

	pr, pw := io.Pipe()
	defer func() { _ = pw.Close() }()

	m := &mouseRaceModel{}
	p := NewProgram(
		m,
		WithContext(t.Context()),
		WithInput(pr),
		WithOutput(io.Discard),
		WithEnvironment([]string{
			"TERM=xterm-256color",
			"TERM_PROGRAM=Apple_Terminal",
		}),
		WithoutSignals(),
		WithWindowSize(80, 24),
	)

	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		_, _ = p.Run()
	}()

	time.Sleep(150 * time.Millisecond)

	const iterations = 100
	for i := range iterations {
		switch i % 4 {
		case 0:
			p.Send(MouseClickMsg{X: i % 80, Y: i % 24, Button: MouseLeft})
		case 1:
			p.Send(MouseMotionMsg{X: i % 80, Y: i % 24})
		case 2:
			p.Send(MouseWheelMsg{X: 0, Y: 0, Button: MouseWheelUp})
		default:
			p.Send(MouseReleaseMsg{X: i % 80, Y: i % 24, Button: MouseLeft})
		}
	}

	p.Quit()
	select {
	case <-runDone:
	case <-time.After(5 * time.Second):
		t.Fatal("program did not exit after Quit")
	}
}

func TestCursedRenderer_insertAboveRestoresDisplayedCursor(t *testing.T) {
	t.Parallel()

	for _, afterRender := range []bool{false, true} {
		for _, tall := range []bool{false, true} {
			for _, syncd := range []bool{false, true} {
				t.Run(fmt.Sprintf("afterRender=%t/tall=%t/syncd=%t", afterRender, tall, syncd), func(t *testing.T) {
					var out bytes.Buffer
					renderer := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 40, 10)
					renderer.syncdUpdates = syncd
					displayed := NewView("Working\n\n\n> input\n\nfooter")
					displayed.Cursor = NewCursor(7, 3)
					renderer.render(displayed)
					if _, err := renderer.flush(false); err != nil {
						t.Fatal(err)
					}

					pending := NewView("\n> input\n\nfooter")
					pending.Cursor = NewCursor(4, 1)
					renderer.render(pending)
					out.Reset()
					payload := "committed scrollback"
					if tall {
						payload = strings.Repeat("committed scrollback\n", 30)
					}
					want := pending.Cursor
					var err error
					if afterRender {
						err = renderer.insertAboveAfterRender(payload)
					} else {
						err = renderer.insertAbove(payload)
					}
					if err != nil {
						t.Fatal(err)
					}
					x, y := renderer.scr.Position()
					if x != want.X || y != want.Y {
						t.Fatalf("cursor = (%d,%d), want (%d,%d)", x, y, want.X, want.Y)
					}
					if !tall {
						raw := strings.TrimSuffix(out.String(), ansi.ResetModeSynchronizedOutput)
						restore := ansi.CursorDown(want.Y) + ansi.CursorForward(want.X)
						if !strings.HasSuffix(raw, restore) {
							t.Fatalf("output missing cursor restoration %q: %q", restore, raw)
						}
					}
					// An unchanged view must not need another redraw to repair
					// the physical cursor position.
					out.Reset()
					if _, err := renderer.flush(false); err != nil {
						t.Fatal(err)
					}
					if out.Len() != 0 {
						t.Fatalf("unchanged view redrew: %q", out.String())
					}
				})
			}
		}
	}
}

func TestCursedRenderer_insertAboveAfterRenderFlushesPendingFrame(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	renderer := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 40, 10)
	renderer.render(NewView("old"))
	if _, err := renderer.flush(false); err != nil {
		t.Fatalf("flush old frame: %v", err)
	}

	out.Reset()
	renderer.render(NewView("new"))
	if err := renderer.insertAboveAfterRender("committed scrollback"); err != nil {
		t.Fatalf("insert above after render: %v", err)
	}

	raw := out.String()
	frameIndex := strings.Index(raw, "new")
	scrollbackIndex := strings.Index(raw, "committed scrollback")
	if frameIndex < 0 {
		t.Fatalf("output missing pending frame flush: %q", raw)
	}
	if scrollbackIndex < 0 {
		t.Fatalf("output missing inserted scrollback: %q", raw)
	}
	if frameIndex > scrollbackIndex {
		t.Fatalf("output inserted scrollback before pending frame flush: %q", raw)
	}
}

func TestCursedRenderer_insertAboveAfterRenderSuppressesAltScreenOutput(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	renderer := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 40, 10)
	renderer.render(NewView("old"))
	if _, err := renderer.flush(false); err != nil {
		t.Fatalf("flush old frame: %v", err)
	}

	out.Reset()
	view := NewView("altscreen frame")
	view.AltScreen = true
	renderer.render(view)
	if err := renderer.insertAboveAfterRender("committed scrollback"); err != nil {
		t.Fatalf("insert above after render: %v", err)
	}

	if raw := out.String(); raw != "" {
		t.Fatalf("altscreen after-render print wrote output: %q", raw)
	}
}

func TestCursedRenderer_insertAboveAfterRenderUsesOneSynchronizedOutputBlock(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	renderer := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 40, 10)
	renderer.syncdUpdates = true
	renderer.render(NewView("old"))
	if _, err := renderer.flush(false); err != nil {
		t.Fatalf("flush old frame: %v", err)
	}

	out.Reset()
	renderer.render(NewView("new"))
	if err := renderer.insertAboveAfterRender("committed scrollback"); err != nil {
		t.Fatalf("insert above after render: %v", err)
	}

	raw := out.String()
	startIndex := strings.Index(raw, ansi.SetModeSynchronizedOutput)
	resetIndex := strings.LastIndex(raw, ansi.ResetModeSynchronizedOutput)
	frameIndex := strings.Index(raw, "new")
	scrollbackIndex := strings.Index(raw, "committed scrollback")
	if startIndex < 0 || resetIndex < 0 {
		t.Fatalf("output missing synchronized output wrapper: %q", raw)
	}
	if frameIndex < 0 || scrollbackIndex < 0 {
		t.Fatalf("output missing frame or scrollback: %q", raw)
	}
	if startIndex > frameIndex || resetIndex < scrollbackIndex {
		t.Fatalf("synchronized output wrapper does not enclose frame and scrollback: %q", raw)
	}
	if earlyReset := strings.Index(raw[:scrollbackIndex], ansi.ResetModeSynchronizedOutput); earlyReset >= 0 {
		t.Fatalf("synchronized output closed before scrollback insertion: %q", raw)
	}
}

func TestCursedRendererInlineShrinkDeletesOldFrame(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	renderer := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 40, 10)
	renderer.render(NewView("old 0\nold 1\nold 2\nold 3\nold 4\nold 5\nold 6"))
	if _, err := renderer.flush(false); err != nil {
		t.Fatalf("flush old frame: %v", err)
	}
	if strings.Contains(out.String(), ansi.DeleteLine(7)) {
		t.Fatal("initial inline frame deleted preexisting rows")
	}

	out.Reset()
	renderer.render(NewView("new 0\nnew 1"))
	if _, err := renderer.flush(false); err != nil {
		t.Fatalf("flush shrunken frame: %v", err)
	}

	raw := out.String()
	if !strings.Contains(raw, ansi.DeleteLine(7)) {
		t.Fatalf("inline shrink did not delete its 7-row old frame: %q", raw)
	}
}

func TestCursedRendererAltToInlineDoesNotDeleteMainScreenRows(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	renderer := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 40, 10)
	altView := NewView("alt")
	altView.AltScreen = true
	renderer.render(altView)
	if _, err := renderer.flush(false); err != nil {
		t.Fatalf("flush alt-screen frame: %v", err)
	}

	out.Reset()
	renderer.render(NewView("inline"))
	if _, err := renderer.flush(false); err != nil {
		t.Fatalf("flush inline frame: %v", err)
	}
	if raw := out.String(); strings.Contains(raw, ansi.DeleteLine(10)) {
		t.Fatalf("alt-to-inline transition deleted main-screen rows: %q", raw)
	}
}

func TestCursedRendererRestartFromAltUsesMainScreenBaseline(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	renderer := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 40, 10)
	renderer.start()
	altView := NewView("alt")
	altView.AltScreen = true
	renderer.render(altView)
	if _, err := renderer.flush(false); err != nil {
		t.Fatalf("flush alt-screen frame: %v", err)
	}
	if err := renderer.close(); err != nil {
		t.Fatalf("close renderer: %v", err)
	}

	out.Reset()
	renderer.start()
	renderer.render(NewView("inline"))
	if _, err := renderer.flush(false); err != nil {
		t.Fatalf("flush restarted inline frame: %v", err)
	}
	raw := out.String()
	if strings.Contains(raw, ansi.ResetModeAltScreenSaveCursor) {
		t.Fatalf("restart exited an alt screen that close had already exited: %q", raw)
	}
	if strings.Contains(raw, ansi.DeleteLine(10)) {
		t.Fatalf("restart from alt deleted main-screen rows: %q", raw)
	}
}

func TestCursedRendererCloseBeforeRestartFlushDoesNotTeardownState(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	renderer := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 40, 10)
	renderer.start()
	view := NewView("alt")
	view.AltScreen = true
	renderer.render(view)
	if _, err := renderer.flush(false); err != nil {
		t.Fatalf("flush alt-screen frame: %v", err)
	}
	if err := renderer.close(); err != nil {
		t.Fatalf("close renderer: %v", err)
	}

	out.Reset()
	renderer.start()
	if err := renderer.close(); err != nil {
		t.Fatalf("close restarted renderer before flush: %v", err)
	}

	raw := out.String()
	if strings.Contains(raw, ansi.PopKittyKeyboard(1)) {
		t.Fatalf("close popped unapplied keyboard state: %q", raw)
	}
	if strings.Contains(raw, ansi.ResetModeAltScreenSaveCursor) {
		t.Fatalf("close exited an alt screen that was not restored: %q", raw)
	}
}

func TestCursedRendererInlineHeightResizeDoesNotRedraw(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	renderer := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 40, 10)
	view := NewView("frame 0\nframe 1\nframe 2")
	renderer.render(view)
	if _, err := renderer.flush(false); err != nil {
		t.Fatalf("flush initial frame: %v", err)
	}

	out.Reset()
	renderer.resize(40, 12)
	renderer.render(view)
	if _, err := renderer.flush(false); err != nil {
		t.Fatalf("flush height-only resize: %v", err)
	}
	if raw := out.String(); raw != "" {
		t.Fatalf("inline height-only resize redrew an unchanged frame: %q", raw)
	}
}

func TestCursedRendererPendingEraseRedrawsUnchangedFrame(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	renderer := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 40, 10)
	view := NewView("frame")
	renderer.render(view)
	if _, err := renderer.flush(false); err != nil {
		t.Fatalf("flush initial frame: %v", err)
	}

	out.Reset()
	renderer.clearScreen()
	renderer.render(view)
	if _, err := renderer.flush(false); err != nil {
		t.Fatalf("flush cleared frame: %v", err)
	}
	raw := out.String()
	if !strings.Contains(raw, ansi.EraseScreenBelow) || !strings.Contains(raw, "frame") {
		t.Fatalf("pending erase did not redraw unchanged frame: %q", raw)
	}
}

// uncomparableColor is a color.Color implementation whose dynamic type is
// uncomparable (it contains a slice), so comparing two values with == panics.
type uncomparableColor struct {
	rgba color.RGBA
	pad  []int
}

func (c uncomparableColor) RGBA() (r, g, b, a uint32) {
	return c.rgba.RGBA()
}

// Fixes: https://github.com/charmbracelet/bubbletea/issues/1848
func TestCursedRenderer_uncomparableViewColors(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	r := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 80, 24)
	r.start()

	red := color.RGBA{R: 0xff, A: 0xff}
	view := NewView("hello")
	view.AltScreen = true
	view.ForegroundColor = uncomparableColor{rgba: red, pad: []int{1}}
	view.BackgroundColor = uncomparableColor{rgba: red, pad: []int{2}}
	view.Cursor = &Cursor{Color: uncomparableColor{rgba: red, pad: []int{3}}}

	// Render the same view twice. The second flush takes the viewEquals
	// early-return path, which compares the color.Color interface values.
	for range 2 {
		r.render(view)
		if _, err := r.flush(false); err != nil {
			t.Fatal(err)
		}
	}
}

// Colors are compared by value: the same color, whatever its type, doesn't
// redraw the view, while a different color or a reset does.
func TestCursedRenderer_viewColorChanges(t *testing.T) {
	t.Parallel()

	red := color.RGBA{R: 0xff, A: 0xff}
	blue := color.RGBA{B: 0xff, A: 0xff}
	for _, tt := range []struct {
		name  string
		set   func(*View, color.Color)
		code  string
		reset string
	}{
		{"foreground", func(v *View, c color.Color) { v.ForegroundColor = c }, "10", "110"},
		{"background", func(v *View, c color.Color) { v.BackgroundColor = c }, "11", "111"},
		{"cursor", func(v *View, c color.Color) { v.Cursor = NewCursor(0, 0); v.Cursor.Color = c }, "12", "112"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var out bytes.Buffer
			r := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 80, 24)
			render := func(c color.Color) bool {
				t.Helper()
				view := NewView("hello")
				tt.set(&view, c)
				r.render(view)
				drew, err := r.flush(false)
				if err != nil {
					t.Fatal(err)
				}
				return drew
			}

			render(uncomparableColor{rgba: red, pad: []int{1}})
			if want := "\x1b]" + tt.code + ";#ff0000\a"; !strings.Contains(out.String(), want) {
				t.Fatalf("missing red color sequence %q in %q", want, out.String())
			}

			out.Reset()
			if render(uncomparableColor{rgba: red, pad: []int{2}}) || out.Len() != 0 {
				t.Fatalf("unchanged color redrew the view: %q", out.String())
			}
			if render(red) || out.Len() != 0 {
				t.Fatalf("the same color of another type redrew the view: %q", out.String())
			}

			render(uncomparableColor{rgba: blue})
			if want := "\x1b]" + tt.code + ";#0000ff\a"; !strings.Contains(out.String(), want) {
				t.Fatalf("missing blue color sequence %q in %q", want, out.String())
			}

			out.Reset()
			render(nil)
			if want := "\x1b]" + tt.reset + "\a"; !strings.Contains(out.String(), want) {
				t.Fatalf("missing color reset %q in %q", want, out.String())
			}
		})
	}
}

func assertInOrder(t *testing.T, got string, wants ...string) {
	t.Helper()
	rest := got
	for _, want := range wants {
		idx := strings.Index(rest, want)
		if idx < 0 {
			t.Fatalf("expected %q to appear after the previous sequences in %q", want, got)
		}
		rest = rest[idx+len(want):]
	}
}

func TestCursedRenderer_restoresKittyKeyboardStack(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	r := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 80, 24)
	r.start()

	view := NewView("hello")
	view.KeyboardEnhancements.ReportEventTypes = true
	pushMain := ansi.PushKittyKeyboard(keyboardEnhancementsFlags(view.KeyboardEnhancements))
	pop := ansi.PopKittyKeyboard(1)

	render := func(v View) {
		t.Helper()
		r.render(v)
		if _, err := r.flush(false); err != nil {
			t.Fatal(err)
		}
	}

	render(view)

	// Stop the renderer (as on suspend or ExecProcess) and start it again:
	// close pops the stack entry, and the first resumed flush pushes the
	// current screen's entry.
	if err := r.close(); err != nil {
		t.Fatal(err)
	}
	restartOffset := out.Len()
	r.start()

	// Enter and leave the alt screen. The terminal keeps a separate Kitty
	// keyboard stack per screen, so each screen gets its own push and pop.
	view.AltScreen = true
	render(view)
	restartOutput := out.String()[restartOffset:]
	enterAlt := ansi.SetModeAltScreenSaveCursor
	assertInOrder(t, restartOutput, enterAlt, pushMain)
	if strings.Contains(restartOutput[:strings.Index(restartOutput, enterAlt)], pushMain) {
		t.Fatalf("restart restored an obsolete main-screen keyboard stack: %q", restartOutput)
	}
	if strings.Contains(restartOutput, pop) {
		t.Fatalf("restart popped a keyboard stack that close had already restored: %q", restartOutput)
	}

	view.AltScreen = false
	render(view)

	if err := r.close(); err != nil {
		t.Fatal(err)
	}

	got := out.String()
	// The flags are pushed once for each screen actually activated: the
	// initial main screen, the alt screen selected before the restarted
	// renderer flushes, and the main screen after leaving alt.
	if n := strings.Count(got, pushMain); n != 3 {
		t.Fatalf("expected kitty keyboard protocol to be pushed 3 times with %q (%d times), got %q", pushMain, n, got)
	}
	if n := strings.Count(got, pop); n != 3 {
		t.Fatalf("expected kitty keyboard protocol to be popped 3 times with %q (%d times), got %q", pop, n, got)
	}
	// Every screen activation pushes exactly once before that screen is popped.
	assertInOrder(t, got,
		pushMain, pop, // initial main screen
		pushMain, pop, // alt screen
		pushMain, pop, // main screen after leaving alt
	)
	if strings.Contains(got, ansi.KittyKeyboard(0, 1)) {
		t.Fatalf("expected kitty keyboard protocol not to be reset in-place with %q, got %q", ansi.KittyKeyboard(0, 1), got)
	}
}

func TestCursedRendererRestartReappliesCurrentViewModes(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	renderer := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 80, 24)
	renderer.start()

	view := NewView("hello")
	view.Cursor = NewCursor(0, 0)
	view.ReportFocus = true
	view.MouseMode = MouseModeAllMotion
	view.WindowTitle = "restored"
	view.ProgressBar = &ProgressBar{State: ProgressBarIndeterminate}
	renderer.render(view)
	if _, err := renderer.flush(false); err != nil {
		t.Fatalf("flush initial frame: %v", err)
	}
	if err := renderer.close(); err != nil {
		t.Fatalf("close renderer: %v", err)
	}

	out.Reset()
	renderer.start()
	renderer.render(view)
	if _, err := renderer.flush(false); err != nil {
		t.Fatalf("flush restarted renderer: %v", err)
	}

	raw := out.String()
	for _, want := range []string{
		ansi.SetModeBracketedPaste,
		ansi.SetModeFocusEvent,
		ansi.SetModeMouseAnyEvent,
		ansi.SetModeMouseExtSgr,
		ansi.SetWindowTitle(view.WindowTitle),
		ansi.SetModeTextCursorEnable,
		ansi.SetIndeterminateProgressBar,
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("restarted renderer did not restore %q in %q", want, raw)
		}
	}
}

func TestCursedRenderer_updatesKittyKeyboardFlagsInPlace(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	r := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 80, 24)

	render := func(v View) {
		t.Helper()
		r.render(v)
		if _, err := r.flush(false); err != nil {
			t.Fatal(err)
		}
	}

	view := NewView("hello")
	render(view)

	// Changing the enhancement flags without switching screens updates the
	// current stack entry in place instead of pushing a new one.
	changed := view
	changed.KeyboardEnhancements.ReportEventTypes = true
	render(changed)

	wantUpdate := ansi.KittyKeyboard(keyboardEnhancementsFlags(changed.KeyboardEnhancements), 1)
	got := out.String()
	if !strings.Contains(got, wantUpdate) {
		t.Fatalf("expected kitty keyboard flags to be updated in place with %q, got %q", wantUpdate, got)
	}
	assertInOrder(t, got,
		ansi.PushKittyKeyboard(keyboardEnhancementsFlags(view.KeyboardEnhancements)),
		wantUpdate,
	)
	if strings.Contains(got, ansi.PopKittyKeyboard(1)) {
		t.Fatalf("expected kitty keyboard protocol not to be popped with %q, got %q", ansi.PopKittyKeyboard(1), got)
	}
	if n := strings.Count(got, ansi.PushKittyKeyboard(0)); n > 1 {
		t.Fatalf("expected kitty keyboard protocol to be pushed once, got %d pushes in %q", n, got)
	}
}

func TestCursedRenderer_restoresGraphemeWidthAfterRestart(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	renderer := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 40, 10)
	view := NewView("hello")
	renderer.render(view)
	if _, err := renderer.flush(false); err != nil {
		t.Fatalf("flush initial frame: %v", err)
	}

	out.Reset()
	renderer.setWidthMethod(ansi.GraphemeWidth)
	renderer.render(view)
	if _, err := renderer.flush(false); err != nil {
		t.Fatalf("flush grapheme-width update: %v", err)
	}
	if raw := out.String(); !strings.Contains(raw, ansi.SetModeUnicodeCore) {
		t.Fatalf("unchanged frame did not flush Unicode core mode: %q", raw)
	}

	out.Reset()
	if err := renderer.close(); err != nil {
		t.Fatalf("close renderer: %v", err)
	}
	if raw := out.String(); !strings.Contains(raw, ansi.ResetModeUnicodeCore) {
		t.Fatalf("close did not reset Unicode core mode: %q", raw)
	}

	out.Reset()
	renderer.start()
	renderer.render(view)
	if _, err := renderer.flush(false); err != nil {
		t.Fatalf("flush restarted renderer: %v", err)
	}
	if raw := out.String(); !strings.Contains(raw, ansi.SetModeUnicodeCore) {
		t.Fatalf("restart did not restore Unicode core mode: %q", raw)
	}
}

func TestCursedRenderer_insertAboveBeforeFirstFlush(t *testing.T) {
	t.Parallel()

	var output bytes.Buffer
	renderer := newCursedRenderer(&output, []string{"TERM=xterm-256color"}, 80, 24)
	renderer.render(NewView("footer"))

	if err := renderer.insertAbove("startup"); err != nil {
		t.Fatal(err)
	}

	// The one-line view is drawn first, then the line is inserted above it,
	// making room for one line rather than for the terminal's height.
	got := output.String()
	frame := "\r" + ansi.EraseScreenBelow + "footer"
	insert := "\r\n" + ansi.CursorUp(1) +
		ansi.InsertLine(1) + ansi.EraseLineRight + "startup" + "\r\n"
	if !strings.HasSuffix(got, frame+insert) {
		t.Fatalf("unexpected insertAbove output:\nwant suffix: %q\n         got: %q", frame+insert, got)
	}
}

// Fixes: https://github.com/charmbracelet/bubbletea/issues/1780
func TestCursedRenderer_resizeStaleFrame(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	r := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 80, 24)

	// Render the initial frame at 80x24.
	initialView := NewView("initial 80x24 content")
	initialView.AltScreen = true
	r.render(initialView)
	if _, err := r.flush(false); err != nil {
		t.Fatal(err)
	}

	out.Reset()

	// Simulate window resize: resize() is called first, updating dimensions.
	r.resize(100, 30)

	// In the race window, the 60Hz ticker fires flush() BEFORE render() provides the new View.
	// flush() must NOT output the stale initialView at the new 100x30 size.
	if _, err := r.flush(false); err != nil {
		t.Fatal(err)
	}

	if out.Len() > 0 {
		t.Fatalf("expected no output during stale resize race window, got %q", out.String())
	}

	// Now render() provides the new View matching the new 100x30 size.
	newView := NewView("resized 100x30 content")
	newView.AltScreen = true
	r.render(newView)

	// The subsequent flush() must draw the new view.
	if _, err := r.flush(false); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), "resized 100x30 content") {
		t.Fatalf("expected output to contain resized view, got %q", out.String())
	}
}

// Fixes: https://github.com/charmbracelet/bubbletea/issues/1802
//
// insertAbove must measure wrapped lines with the active screen buffer's
// width method. When the terminal never answers the Unicode-core query the
// buffer stays on WcWidth, but insertAbove used grapheme semantics, so wide
// grapheme clusters inserted the wrong number of lines.
func TestCursedRenderer_insertAboveUsesActiveWidthMethod(t *testing.T) {
	t.Parallel()

	insertNewlines := func(method ansi.Method, s string) int {
		var out bytes.Buffer
		r := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 8, 4)
		r.setWidthMethod(method)
		if got := r.cellbuf.WidthMethod(); got != method {
			t.Fatalf("expected width method %v, got %v", method, got)
		}
		if err := r.insertAbove(s); err != nil {
			t.Fatal(err)
		}
		// One "\n" per inserted line, plus the trailing newline after each
		// printed line.
		return bytes.Count(out.Bytes(), []byte("\n"))
	}

	// "👨‍👩‍👧‍👦" is a single grapheme cluster (width 2) made of four wide
	// codepoints (width 8), so the wrapped-line count differs per method.
	// With an 8-column buffer: grapheme width 8 fits in 1 row, wcwidth 14
	// wraps to 2 rows.
	const line = "👨‍👩‍👧‍👦aaaaaa"

	// WcWidth fallback: 1 line + (14-1)/8 extra -> 2 inserted lines, 3 newlines.
	if got := insertNewlines(ansi.WcWidth, line); got != 3 {
		t.Errorf("WcWidth: expected 3 newlines, got %d", got)
	}

	// GraphemeWidth (Unicode-core mode): 1 line + (8-1)/8 extra -> 1 inserted
	// line, 2 newlines.
	if got := insertNewlines(ansi.GraphemeWidth, line); got != 2 {
		t.Errorf("GraphemeWidth: expected 2 newlines, got %d", got)
	}
}

func TestCursedRenderer_insertAboveLineBoundaries(t *testing.T) {
	t.Parallel()

	const width = 40
	tests := []struct {
		name string
		line string
		rows int
	}{
		{name: "short", line: strings.Repeat("-", width-2) + "#", rows: 1},
		{name: "exact width", line: strings.Repeat("-", width-1) + "#", rows: 1},
		{name: "one cell over", line: strings.Repeat("-", width) + "#", rows: 2},
		{name: "two exact rows", line: strings.Repeat("-", 2*width-1) + "#", rows: 2},
		{name: "three exact rows", line: strings.Repeat("-", 3*width-1) + "#", rows: 3},
		{name: "wide characters", line: strings.Repeat("界", width-1) + "-#", rows: 2},
		{name: "styled", line: "\x1b[31m" + strings.Repeat("-", 2*width-1) + "#" + ansi.ResetStyle, rows: 2},
		{name: "multiple lines", line: strings.Repeat("-", width-1) + "#\n" + strings.Repeat("-", 2*width-1) + "#", rows: 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var out bytes.Buffer
			// The screen has room for the lines above the view.
			r := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, width, 8)
			r.render(NewView("view\nview"))
			if _, err := r.flush(false); err != nil {
				t.Fatal(err)
			}
			out.Reset()
			r.scr.SetPosition(0, 0)
			if err := r.insertAbove(tt.line); err != nil {
				t.Fatal(err)
			}

			got := out.String()
			prefix := "\r" + ansi.CursorDown(1) + strings.Repeat("\n", tt.rows) + ansi.CursorUp(tt.rows+1) + ansi.InsertLine(tt.rows)
			if !strings.HasPrefix(got, prefix) {
				t.Fatalf("expected room for %d terminal rows with prefix %q, got %q", tt.rows, prefix, got)
			}
			for _, line := range strings.Split(tt.line, "\n") {
				if ansi.StringWidth(line)%width == 0 && strings.Contains(got, line+ansi.EraseLineRight) {
					t.Fatalf("erasing at the right margin would delete the inserted line's last cell, got %q", got)
				}
			}
		})
	}
}

func TestCursedRenderer_insertAboveFlushesQueuedView(t *testing.T) {
	var output bytes.Buffer
	r := newCursedRenderer(
		&output,
		[]string{"TERM=xterm-256color", "TERM_PROGRAM=Apple_Terminal"},
		80,
		24,
	)

	r.render(NewView("stale frame\nstale row"))
	if _, err := r.flush(false); err != nil {
		t.Fatalf("flush initial view: %v", err)
	}

	output.Reset()
	r.render(NewView("current frame"))
	if err := r.insertAbove("committed block"); err != nil {
		t.Fatalf("insert above: %v", err)
	}

	if r.lastView == nil || r.lastView.Content != "current frame" {
		t.Fatalf("insertAbove did not flush the queued view: %#v", r.lastView)
	}
	written := output.String()
	currentAt := strings.Index(written, "current frame")
	committedAt := strings.Index(written, "committed block")
	if currentAt < 0 || committedAt < 0 {
		t.Fatalf("output missing markers (current=%d, committed=%d): %q", currentAt, committedAt, written)
	}
	if currentAt > committedAt {
		t.Fatalf("inserted scrollback before flushing current frame: %q", written)
	}
}

// Fixes: https://github.com/charmbracelet/bubbletea/issues/1881
func TestCursedRenderer_insertAboveAfterLeavingAltScreen(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	r := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 80, 24)
	alt := NewView("alt screen view")
	alt.AltScreen = true
	r.render(alt)
	if _, err := r.flush(false); err != nil {
		t.Fatal(err)
	}

	// The update leaves the alt screen and prints a line before the next
	// frame is drawn. The line must be printed on the normal screen, after
	// leaving the alt screen, or it is lost with it.
	r.render(NewView("inline view"))
	if err := r.insertAbove("printed line"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.flush(false); err != nil {
		t.Fatal(err)
	}

	got := out.String()
	assertInOrder(t, got, ansi.SetModeAltScreenSaveCursor, ansi.ResetModeAltScreenSaveCursor, "inline view", "printed line")
	if n := strings.Count(got, "printed line"); n != 1 {
		t.Fatalf("expected the line to be printed once, got %d times in %q", n, got)
	}
}

func TestCursedRenderer_insertAboveBeforeEnteringAltScreen(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	r := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 80, 24)
	r.render(NewView("inline view"))
	if _, err := r.flush(false); err != nil {
		t.Fatal(err)
	}

	// The update enters the alt screen and prints a line before the next
	// frame is drawn. The line is printed on the normal screen, before
	// entering the alt screen, so it's still there after leaving it.
	alt := NewView("alt screen view")
	alt.AltScreen = true
	r.render(alt)
	if err := r.insertAbove("printed line"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.flush(false); err != nil {
		t.Fatal(err)
	}

	assertInOrder(t, out.String(), "inline view", "printed line", ansi.SetModeAltScreenSaveCursor, "alt screen view")
}

// Lines printed above an inline frame that don't fit on the screen with it go
// into the scrollback. The frame stays whole: rather than scrolled up into the
// scrollback to make room, it's erased, the lines are written where it was,
// and it's drawn again below them.
func TestCursedRenderer_insertAboveNoRoom(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		rows  int // of the frame, on a 6-row screen
		lines string
	}{
		{"frame as tall as the screen", 6, "printed"},
		{"frame taller than the screen", 8, "printed"},
		{"lines taller than the room above", 5, "printed\nprinted"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			r := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 12, 6)
			var rows []string
			for i := range tt.rows {
				rows = append(rows, fmt.Sprintf("row%d", i))
			}
			r.render(NewView(strings.Join(rows, "\n")))
			if _, err := r.flush(false); err != nil {
				t.Fatal(err)
			}
			_, y := r.scr.Position()
			out.Reset()

			if err := r.insertAbove(tt.lines); err != nil {
				t.Fatal(err)
			}
			got := out.String()
			// The erase doesn't start in the frame's top left cell. When the
			// frame fills the screen, that's the screen's corner, and tmux
			// takes an erase from there for a clear and first copies the
			// screen into its scrollback.
			erase := "\r" + ansi.CursorUp(y) + ansi.EraseLineRight + ansi.CursorForward(1) + ansi.EraseScreenBelow + "\r"
			if !strings.HasPrefix(got, erase) {
				t.Fatalf("expected the frame to be erased from its top with %q, got %q", erase, got)
			}
			// The rows of the frame the screen shows are drawn below the lines.
			want := strings.Split(tt.lines, "\n")
			want = append(want, rows[max(len(rows)-6, 0):]...)
			assertInOrder(t, got, want...)
		})
	}

	// When the lines fit above the frame, room is made for them, and the
	// frame isn't drawn again.
	var out bytes.Buffer
	r := newCursedRenderer(&out, []string{"TERM=xterm-256color"}, 12, 6)
	r.render(NewView("row0\nrow1\nrow2\nrow3\nrow4"))
	if _, err := r.flush(false); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := r.insertAbove("printed"); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, ansi.InsertLine(1)+ansi.EraseLineRight+"printed") || strings.Contains(got, "row") {
		t.Fatalf("expected the line to be inserted above the frame, got %q", got)
	}
}
