package main

import (
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// panelSlideDuration is how long the folder sidebar, the inspector and the
// filmstrip take to slide in or out.
const panelSlideDuration = 250 * time.Millisecond

// panelSlide animates the commit that opens or closes a panel: its slot
// grows or shrinks, its content slides with the slot's inner edge, and the
// stage, the photo on it and the floating controls move and resize with it.
// The floating toggle a closed sidebar leaves fades as it comes and goes.
var panelSlide = core.LayoutAnimation{
	Create: &core.LayoutTransition{Curve: core.LayoutEaseInEaseOut, Duration: panelSlideDuration, Property: core.LayoutOpacity},
	Update: &core.LayoutTransition{Curve: core.LayoutEaseInEaseOut, Duration: panelSlideDuration},
	Delete: &core.LayoutTransition{Curve: core.LayoutEaseInEaseOut, Duration: panelSlideDuration, Property: core.LayoutOpacity},
}

// panelEdge is the window edge a panel slides in from.
type panelEdge uint8

const (
	panelLeft panelEdge = iota
	panelRight
	panelBottom
)

// panel is a sidebar's or the filmstrip's state on screen: mounted holds its
// content, open gives its slot the panel's full size, and hidden hides the
// content of a closed panel kept built.
//
// Opening mounts the content in a slot of no size, then opens the slot in
// the next commit, animated, so the content slides in from the window's
// edge; closing shrinks the slot, animated, and hides the content once it
// has slid out. The content stays built, hidden, so opening the panel again
// shows the views it has rather than building them anew, which takes the
// main thread several times as long; a panel whose keep says so is taken
// down instead (keep). Shown again with what it showed as it hid (mark),
// the content slides in at once; otherwise it catches up in the slot of no
// size first, as it mounts. Only the user's toggle slides it: anything else
// that shows or hides it (the grid taking the stage, the last photo going)
// does so at once.
type panel struct {
	area    *core.Ref // the view whose layout the slide animates
	mounted *core.Signal[bool]
	open    *core.Signal[bool]
	hidden  *core.Signal[bool]
	target  bool // where the panel is headed
	gen     int  // the latest change, so a superseded step does nothing

	// keep, when set, says what a closed panel's content shows that it
	// can't follow unseen (the folder the filmstrip's cells load
	// thumbnails for): the content stays built while keep returns what it
	// returned as the panel hid, keptAs.
	keep   func() any
	keptAs any

	// mark, when set, says what the content shows that it holds unseen
	// while hidden (the Inspector's photo, the filmstrip's scroll): marked
	// is what it returned as the panel hid.
	mark   func() any
	marked any
}

// newPanel makes a panel that slides within area, the view holding it and
// what it pushes and resizes.
func newPanel(cx *core.Scope, area *core.Ref) *panel {
	return &panel{area: area, mounted: core.NewSignal(cx, false), open: core.NewSignal(cx, false), hidden: core.NewSignal(cx, false)}
}

// built says whether p's content is built: mounted, and not hidden for
// something keep no longer returns.
func (p *panel) built() bool {
	if !p.mounted.Get() {
		return false
	}
	return !p.hidden.Get() || p.keep == nil || p.keep() == p.keptAs
}

// hide hides p's content, kept built while keep returns what it does now.
func (p *panel) hide() {
	if p.keep != nil {
		p.keptAs = p.keep()
	}
	if p.mark != nil {
		p.marked = p.mark()
	}
	p.hidden.Set(true)
}

// kept says whether p's content is built, hidden, showing what mark
// returns now.
func (p *panel) kept() bool {
	return p.hidden.Get() && p.built() && (p.mark == nil || p.mark() == p.marked)
}

// follow keeps p showing while want says so, sliding when toggled changes.
func (p *panel) follow(cx *core.Scope, want, toggled func() bool) {
	started, last := false, false
	cx.Effect(func() {
		w, t := want(), toggled()
		animate := started && t != last
		started, last = true, t
		p.set(cx, w, animate)
	})
}

func (p *panel) set(cx *core.Scope, want, animate bool) {
	if want == p.target {
		return
	}
	p.target = want
	p.gen++
	gen := p.gen
	// What set arms later (a frame callback, a timer) it arms from a post,
	// under cx, rather than under the effect that calls set, whose next run
	// would dispose of it.
	switch {
	case !animate:
		p.open.Set(want)
		if want {
			p.mounted.Set(true)
			p.hidden.Set(false)
		} else if p.mounted.GetUntracked() {
			// What keep reads is not what the effect calling set follows.
			cx.Untrack(p.hide)
		}
	case want && core.Untracked(cx, p.kept):
		// Kept as it was: it shows and slides in the same commit.
		p.hidden.Set(false)
		p.area.AnimateLayout(panelSlide)
		p.open.Set(true)
	case want && (!p.mounted.GetUntracked() || p.hidden.GetUntracked()):
		// The content mounts, or shows again, in a slot of no size first,
		// and the slot opens at the next frame, once the platform has it,
		// so the content slides in rather than fading in where it ends.
		p.mounted.Set(true)
		p.hidden.Set(false)
		cx.Post(func() {
			cx.RequestAnimationFrame(func(time.Time) {
				if p.gen == gen {
					p.area.AnimateLayout(panelSlide)
					p.open.Set(true)
				}
			})
		})
	case want:
		// Reopened while still sliding out.
		p.area.AnimateLayout(panelSlide)
		p.open.Set(true)
	default:
		p.area.AnimateLayout(panelSlide)
		p.open.Set(false)
		cx.Post(func() {
			cx.AfterFunc(panelSlideDuration, func() {
				if p.gen == gen {
					p.hide()
				}
			})
		})
	}
}

// slot is where p shows at edge: a box that clips what it holds, size wide
// (tall at the bottom) while p is open and of no size while it is closed, so
// content, pinned to the box's inner edge, slides with that edge.
func (p *panel) slot(testID string, edge panelEdge, size core.Points, content func(*core.Scope) core.Node) core.Node {
	inner := core.Style{Position: core.Absolute}
	switch edge {
	case panelLeft:
		inner.Top, inner.Bottom, inner.Right, inner.Width, inner.Direction = core.Pt(0), core.Pt(0), core.Pt(0), core.Pt(size), core.Row
	case panelRight:
		inner.Top, inner.Bottom, inner.Left, inner.Width, inner.Direction = core.Pt(0), core.Pt(0), core.Pt(0), core.Pt(size), core.Row
	case panelBottom:
		inner.Left, inner.Right, inner.Top, inner.Height = core.Pt(0), core.Pt(0), core.Pt(0), core.Pt(size)
	}
	return core.Show{When: p.built, Then: func(cx *core.Scope) core.Node {
		return core.View{
			TestID: testID,
			StyleFunc: func() core.Style {
				var n core.Points
				if p.open.Get() {
					n = size
				}
				s := core.Style{FlexShrink: core.NoShrink, Overflow: core.Hidden}
				if edge == panelBottom {
					s.Height = core.Pt(n)
				} else {
					s.Width = core.Pt(n)
				}
				return s
			},
			Children: []core.Node{core.View{
				StyleFunc: func() core.Style {
					s := inner
					if p.hidden.Get() {
						// Hidden, it draws nothing and takes no clicks,
						// focus or VoiceOver.
						s.Visibility = core.VisibilityHidden
					}
					return s
				},
				Children: []core.Node{content(cx)},
			}},
		}
	}}
}
