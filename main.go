package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"gioui.org/app"
	"gioui.org/font/gofont"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/skip2/go-qrcode"
	"golang.design/x/clipboard"
)

var (
	ColBg      = color.NRGBA{R: 5, G: 5, B: 5, A: 255}
	ColRed     = color.NRGBA{R: 220, G: 20, B: 60, A: 255}
	ColWhite   = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	ColInputBg = color.NRGBA{R: 25, G: 25, B: 25, A: 255}
	ColGray    = color.NRGBA{R: 40, G: 40, B: 40, A: 255}
)

type Item struct {
	LongURL   string    `json:"long_url"`
	Clicks    int       `json:"clicks"`
	CreatedAt time.Time `json:"created_at"`
	DelBtn    widget.Clickable
}

type App struct {
	mu     sync.RWMutex
	urls   map[string]*Item
	keys   []string
	wakeup chan struct{}
	th     *material.Theme

	uIn, aIn   widget.Editor
	uClk, aClk widget.Clickable
	btn, cBtn  widget.Clickable
	list       layout.List

	res, copyMsg string
	qrImg        paint.ImageOp
	isErr        bool
}

func main() {
	clipboard.Init()
	a := &App{
		urls:    make(map[string]*Item),
		wakeup:  make(chan struct{}, 1),
		copyMsg: "Copy",
	}
	a.list.Axis = layout.Vertical

	if f, err := os.ReadFile("links.json"); err == nil {
		json.Unmarshal(f, &a.urls)
	}
	a.refresh()

	go a.serve()
	go a.runWindow()

	app.Main()
}

func (a *App) runWindow() {
	w := new(app.Window)
	w.Option(app.Title("Shortener"), app.Size(unit.Dp(450), unit.Dp(750)))

	a.th = material.NewTheme()
	a.th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	a.uIn.SingleLine, a.uIn.Submit = true, true
	a.aIn.SingleLine, a.aIn.Submit = true, true

	go func() {
		for range a.wakeup {
			w.Invalidate()
		}
	}()

	var ops op.Ops
	for {
		e := w.Event()
		switch e := e.(type) {
		case app.DestroyEvent:
			a.save()
			os.Exit(0)
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			a.events(gtx, w)
			paint.Fill(gtx.Ops, ColBg)
			a.draw(gtx)
			e.Frame(gtx.Ops)
		}
	}
}

func (a *App) events(gtx layout.Context, w *app.Window) {
	submit := a.btn.Clicked(gtx)
	for {
		ev, ok := a.uIn.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok {
			submit = true
		}
	}
	for {
		ev, ok := a.aIn.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok {
			submit = true
		}
	}
	if submit {
		a.process(gtx)
	}

	if a.cBtn.Clicked(gtx) {
		clipboard.Write(clipboard.FmtText, []byte(a.res))
		a.copyMsg = "Copied"
		time.AfterFunc(2*time.Second, func() { a.copyMsg = "Copy"; a.wakeup <- struct{}{} })
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	for k, v := range a.urls {
		if v.DelBtn.Clicked(gtx) {
			delete(a.urls, k)
			a.refresh()
			a.save()
			break
		}
	}
}

func (a *App) process(gtx layout.Context) {
	u, al := strings.TrimSpace(a.uIn.Text()), strings.TrimSpace(a.aIn.Text())

	if u == "" {
		a.res, a.isErr = "Введи ссылку", true
		return
	}

	if !strings.HasPrefix(u, "http") {
		u = "https://" + u
	}

	parsed, err := url.ParseRequestURI(u)
	if err != nil || !strings.Contains(parsed.Host, ".") {
		a.res, a.isErr = "Некорректный URL", true
		return
	}

	if al == "" {
		al = fmt.Sprintf("%x", rand.Int31())[:4]
	}

	a.mu.Lock()
	a.urls[al] = &Item{LongURL: u, CreatedAt: time.Now()}
	a.refresh()
	a.save()
	a.mu.Unlock()

	a.res, a.isErr = "http://localhost:8080/"+al, false
	q, _ := qrcode.New(a.res, qrcode.Medium)
	a.qrImg = paint.NewImageOp(q.Image(512))

	a.uIn.SetText("")
	a.aIn.SetText("")
	gtx.Execute(key.FocusCmd{Tag: nil})
}

func (a *App) draw(gtx layout.Context) layout.Dimensions {
	title := material.H4(a.th, "Shortener")
	title.Color = ColWhite

	btn := material.Button(a.th, &a.btn, "СОКРАТИТЬ")
	btn.Background = ColRed

	header := layout.Inset{Bottom: 25}.Layout

	wideBtn := func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Inset{Top: 20}.Layout(gtx, btn.Layout)
	}

	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return header(gtx, title.Layout) }),
		layout.Rigid(a.layoutInputs),
		layout.Rigid(wideBtn),
		layout.Rigid(a.layoutRes),
		layout.Flexed(1, a.layoutHistory),
	}

	return layout.UniformInset(30).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (a *App) layoutInputs(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.layoutInput(gtx, &a.uIn, "Ссылка", &a.uClk)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(15)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.layoutInput(gtx, &a.aIn, "Свой путь", &a.aClk)
		}),
	)
}

func (a *App) layoutInput(gtx layout.Context, ed *widget.Editor, hint string, clk *widget.Clickable) layout.Dimensions {
	if clk.Clicked(gtx) {
		gtx.Execute(key.FocusCmd{Tag: ed})
	}

	size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(45))

	stack := clip.UniformRRect(image.Rectangle{Max: size}, 4).Push(gtx.Ops)
	paint.Fill(gtx.Ops, ColInputBg)
	stack.Pop()

	clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: size}
	})

	e := material.Editor(a.th, ed, hint)
	e.Color = ColWhite
	e.HintColor = color.NRGBA{120, 120, 120, 255}

	return layout.Inset{Top: 12, Bottom: 12, Left: 12, Right: 12}.Layout(gtx, e.Layout)
}

func (a *App) layoutRes(gtx layout.Context) layout.Dimensions {
	if a.res == "" {
		return layout.Dimensions{}
	}

	topMargin := gtx.Dp(24)
	trans := op.Offset(image.Pt(0, topMargin)).Push(gtx.Ops)

	children := []layout.FlexChild{
		layout.Rigid(a.layoutResTextAndCopy),
		layout.Rigid(a.layoutResQR),
	}

	dims := layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx, children...)
	trans.Pop()

	dims.Size.Y += topMargin
	return dims
}

func (a *App) layoutResTextAndCopy(gtx layout.Context) layout.Dimensions {
	col := ColWhite
	if a.isErr {
		col = ColRed
	}

	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			t := material.Body2(a.th, a.res)
			t.Color = col
			return t.Layout(gtx)
		}),
		layout.Rigid(a.layoutCopyBtn),
	)
}

func (a *App) layoutCopyBtn(gtx layout.Context) layout.Dimensions {
	if a.isErr {
		return layout.Dimensions{}
	}

	b := material.Button(a.th, &a.cBtn, a.copyMsg)
	b.Background = ColGray
	return b.Layout(gtx)
}

func (a *App) layoutResQR(gtx layout.Context) layout.Dimensions {
	if a.isErr {
		return layout.Dimensions{}
	}

	topMargin := gtx.Dp(20)

	gtx.Constraints.Max.Y -= topMargin

	trans := op.Offset(image.Pt(0, topMargin)).Push(gtx.Ops)

	gtx.Constraints.Min.X = gtx.Constraints.Max.X

	dims := layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return a.drawQRCode(gtx, 180)
	})
	trans.Pop()

	dims.Size.Y += topMargin
	return dims
}

func (a *App) drawQRCode(gtx layout.Context, size int) layout.Dimensions {
	sz := gtx.Dp(unit.Dp(float32(size)))
	gtx.Constraints = layout.Exact(image.Pt(sz, sz))

	paint.FillShape(gtx.Ops, ColWhite, clip.Rect{Max: gtx.Constraints.Min}.Op())

	return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		a.qrImg.Filter = paint.FilterNearest
		img := widget.Image{Src: a.qrImg, Fit: widget.Contain}
		return img.Layout(gtx)
	})
}

func (a *App) layoutHistory(gtx layout.Context) layout.Dimensions {
	a.mu.RLock()
	hasKeys := len(a.keys) > 0
	a.mu.RUnlock()

	if !hasKeys {
		return layout.Dimensions{}
	}

	topOffset := gtx.Dp(30)
	trans := op.Offset(image.Pt(0, topOffset)).Push(gtx.Ops)

	children := []layout.FlexChild{
		layout.Rigid(a.layoutHistoryHeader),
		layout.Flexed(1, a.layoutHistoryList),
	}

	dims := layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	trans.Pop()

	dims.Size.Y += topOffset
	return dims
}

func (a *App) layoutHistoryList(gtx layout.Context) layout.Dimensions {
	a.mu.RLock()
	defer a.mu.RUnlock()

	return a.list.Layout(gtx, len(a.keys), func(gtx layout.Context, i int) layout.Dimensions {
		return a.layoutHistoryRow(gtx, a.keys[i])
	})
}

func (a *App) layoutHistoryHeader(gtx layout.Context) layout.Dimensions {
	return layout.Inset{Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		l := material.Caption(a.th, "ИСТОРИЯ")
		l.Color = ColRed
		return l.Layout(gtx)
	})
}

func (a *App) layoutHistoryRow(gtx layout.Context, key string) layout.Dimensions {
	item := a.urls[key]
	return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return a.layoutHistoryFlex(gtx, key, item)
	})
}

func (a *App) layoutHistoryFlex(gtx layout.Context, key string, item *Item) layout.Dimensions {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			t := material.Body2(a.th, fmt.Sprintf("/%s  •  %d clk", key, item.Clicks))
			t.Color = ColWhite
			return t.Layout(gtx)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.layoutDeleteBtn(gtx, &item.DelBtn)
		}),
	)
}

func (a *App) layoutDeleteBtn(gtx layout.Context, btn *widget.Clickable) layout.Dimensions {
	sz := image.Pt(gtx.Dp(28), gtx.Dp(28))
	gtx.Constraints = layout.Exact(sz)

	bg := ColGray
	if btn.Hovered() {
		bg = ColRed
	}

	stack := clip.UniformRRect(image.Rectangle{Max: sz}, 4).Push(gtx.Ops)
	paint.Fill(gtx.Ops, bg)
	stack.Pop()

	btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: sz}
	})

	ic := material.Caption(a.th, "✕")
	ic.Color = ColWhite

	return layout.Center.Layout(gtx, ic.Layout)
}

func (a *App) refresh() {
	a.keys = make([]string, 0, len(a.urls))
	for k := range a.urls {
		a.keys = append(a.keys, k)
	}
	sort.Slice(a.keys, func(i, j int) bool { return a.urls[a.keys[i]].CreatedAt.After(a.urls[a.keys[j]].CreatedAt) })
}

func (a *App) save() {
	js, _ := json.MarshalIndent(a.urls, "", " ")
	os.WriteFile("links.json", js, 0644)
}

func (a *App) serve() {
	handler := func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		item, exists := a.urls[strings.TrimPrefix(r.URL.Path, "/")]
		if exists {
			item.Clicks++
			a.save()
		}
		a.mu.Unlock()

		if !exists {
			fmt.Fprint(w, "Not found")
			return
		}

		select {
		case a.wakeup <- struct{}{}:
		default:
		}
		http.Redirect(w, r, item.LongURL, http.StatusFound)
	}
	http.ListenAndServe(":8080", http.HandlerFunc(handler))
}
