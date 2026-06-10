package main

import (
	"fmt"
	"image"
	"image/color"
	"net/http"
	"os"
	"path/filepath"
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

type FormPanel struct {
	urlInput   widget.Editor
	aliasInput widget.Editor
	urlClick   widget.Clickable
	aliasClick widget.Clickable
	shortenBtn widget.Clickable
}

type DisplayState struct {
	resultURL    string
	copyMessage  string
	qrImage      paint.ImageOp
	isError      bool
	copyBtn      widget.Clickable
	historyItems []Item
	deleteClicks []widget.Clickable
}

type App struct {
	window       *app.Window
	theme        *material.Theme
	service      *LinkService
	form         FormPanel
	display      DisplayState
	historyList  layout.List
	mu           sync.Mutex
	needsRefresh bool
}

func NewApp(service *LinkService) *App {
	return &App{
		service: service,
		display: DisplayState{
			copyMessage: "Copy",
		},
	}
}

func main() {
	clipboard.Init()

	storagePath := os.Getenv("STORAGE_PATH")
	if storagePath == "" {
		configDir, _ := os.UserConfigDir()
		storagePath = filepath.Join(configDir, "Shortener", "links.db")
	}
	_ = os.MkdirAll(filepath.Dir(storagePath), 0755)

	storage := NewStorage(storagePath)
	service := NewLinkService(storage)
	a := NewApp(service)
	a.historyList.Axis = layout.Vertical

	a.needsRefresh = true

	service.OnUpdate(func() {
		a.mu.Lock()
		a.needsRefresh = true
		a.mu.Unlock()
		if a.window != nil {
			a.window.Invalidate()
		}
	})

	addr := os.Getenv("PORT")
	if addr == "" {
		addr = ":8080"
	}

	go startServer(addr, service)
	go a.runWindow()

	app.Main()
}

func (a *App) runWindow() {
	w := new(app.Window)
	w.Option(app.Title("Shortener"), app.Size(unit.Dp(450), unit.Dp(750)))
	a.window = w

	a.theme = material.NewTheme()
	a.theme.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	a.form.urlInput.SingleLine, a.form.urlInput.Submit = true, true
	a.form.aliasInput.SingleLine, a.form.aliasInput.Submit = true, true

	var ops op.Ops

	for {
		e := w.Event()
		switch e := e.(type) {
		case app.DestroyEvent:
			os.Exit(0)
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			a.events(gtx)
			a.mu.Lock()
			if a.needsRefresh {
				a.refresh()
				a.needsRefresh = false
			}
			a.mu.Unlock()
			paint.Fill(gtx.Ops, ColBg)
			a.draw(gtx)
			e.Frame(gtx.Ops)
		}
	}
}

func (a *App) events(gtx layout.Context) {
	submit := a.form.shortenBtn.Clicked(gtx)
	for {
		ev, ok := a.form.urlInput.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok {
			submit = true
		}
	}
	for {
		ev, ok := a.form.aliasInput.Update(gtx)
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

	if a.display.copyBtn.Clicked(gtx) {
		clipboard.Write(clipboard.FmtText, []byte(a.display.resultURL))
		a.display.copyMessage = "Copied"
		time.AfterFunc(2*time.Second, func() {
			a.display.copyMessage = "Copy"
			a.window.Invalidate()
		})
	}

	for i := 0; i < len(a.display.deleteClicks); i++ {
		if a.display.deleteClicks[i].Clicked(gtx) {
			a.service.Delete(a.display.historyItems[i].Key)
			a.mu.Lock()
			a.needsRefresh = true
			a.mu.Unlock()
		}
	}
}

func (a *App) process(gtx layout.Context) {
	u := strings.TrimSpace(a.form.urlInput.Text())
	al := strings.TrimSpace(a.form.aliasInput.Text())

	k, err := a.service.Shorten(u, al)
	if err != nil {
		a.display.resultURL = err.Error()
		a.display.isError = true
		return
	}
	a.mu.Lock()
	a.needsRefresh = true
	a.mu.Unlock()

	a.display.resultURL = "http://localhost:8080/" + k
	a.display.isError = false

	if img, err := generateQR(a.display.resultURL); err == nil {
		a.display.qrImage = img
	}

	a.form.urlInput.SetText("")
	a.form.aliasInput.SetText("")
	gtx.Execute(key.FocusCmd{Tag: nil})
}

func (a *App) draw(gtx layout.Context) layout.Dimensions {
	title := material.H4(a.theme, "Shortener")
	title.Color = ColWhite

	btn := material.Button(a.theme, &a.form.shortenBtn, "Сократить")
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
			return a.layoutInput(gtx, &a.form.urlInput, "Ссылка", &a.form.urlClick)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(15)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.layoutInput(gtx, &a.form.aliasInput, "Своя ссылка", &a.form.aliasClick)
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

	e := material.Editor(a.theme, ed, hint)
	e.Color = ColWhite
	e.HintColor = color.NRGBA{R: 120, G: 120, B: 120, A: 255}

	return layout.Inset{Top: 12, Bottom: 12, Left: 12, Right: 12}.Layout(gtx, e.Layout)
}

func (a *App) layoutRes(gtx layout.Context) layout.Dimensions {
	if a.display.resultURL == "" {
		return layout.Dimensions{}
	}

	topMargin := gtx.Dp(24)
	trans := op.Offset(image.Pt(0, topMargin)).Push(gtx.Ops)

	children := []layout.FlexChild{
		layout.Rigid(a.layoutResultField),
		layout.Rigid(a.layoutResultQR),
	}

	dims := layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx, children...)
	trans.Pop()

	dims.Size.Y += topMargin
	return dims
}

func (a *App) layoutResultField(gtx layout.Context) layout.Dimensions {
	col := ColWhite
	if a.display.isError {
		col = ColRed
	}

	textLabel := layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		t := material.Body2(a.theme, a.display.resultURL)
		t.Color = col
		return t.Layout(gtx)
	})

	if a.display.isError {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, textLabel)
	}

	copyBtn := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		b := material.Button(a.theme, &a.display.copyBtn, a.display.copyMessage)
		b.Background = ColGray
		return b.Layout(gtx)
	})

	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, textLabel, copyBtn)
}

func (a *App) layoutResultQR(gtx layout.Context) layout.Dimensions {
	if a.display.isError {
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
		a.display.qrImage.Filter = paint.FilterNearest
		img := widget.Image{Src: a.display.qrImage, Fit: widget.Contain}
		return img.Layout(gtx)
	})
}

func (a *App) layoutHistory(gtx layout.Context) layout.Dimensions {
	if len(a.display.historyItems) == 0 {
		return layout.Dimensions{}
	}

	topOffset := gtx.Dp(30)
	trans := op.Offset(image.Pt(0, topOffset)).Push(gtx.Ops)

	header := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			l := material.Caption(a.theme, "ИСТОРИЯ")
			l.Color = ColRed
			return l.Layout(gtx)
		})
	})

	list := layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		return a.historyList.Layout(gtx, len(a.display.historyItems), func(gtx layout.Context, i int) layout.Dimensions {
			return a.layoutHistoryRow(gtx, i)
		})
	})

	dims := layout.Flex{Axis: layout.Vertical}.Layout(gtx, header, list)
	trans.Pop()

	dims.Size.Y += topOffset
	return dims
}

func (a *App) layoutHistoryRow(gtx layout.Context, index int) layout.Dimensions {
	item := a.display.historyItems[index]

	label := layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		t := material.Body2(a.theme, fmt.Sprintf("/%s  •  %d clk", item.Key, item.Clicks))
		t.Color = ColWhite
		return t.Layout(gtx)
	})

	button := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return a.layoutDeleteBtn(gtx, &a.display.deleteClicks[index])
	})

	return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, label, button)
	})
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

	ic := material.Caption(a.theme, "✕")
	ic.Color = ColWhite

	return layout.Center.Layout(gtx, ic.Layout)
}

func (a *App) refresh() {
	all := a.service.GetAll()
	keys := make([]string, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		return all[keys[i]].CreatedAt.After(all[keys[j]].CreatedAt)
	})

	a.display.historyItems = make([]Item, len(keys))
	a.display.deleteClicks = make([]widget.Clickable, len(keys))
	for i, k := range keys {
		item := all[k]
		item.Key = k
		a.display.historyItems[i] = item
	}
}

func generateQR(text string) (paint.ImageOp, error) {
	q, err := qrcode.New(text, qrcode.Medium)
	if err != nil {
		return paint.ImageOp{}, err
	}
	return paint.NewImageOp(q.Image(512)), nil
}

func startServer(addr string, service *LinkService) {
	http.ListenAndServe(addr, newRedirectHandler(service))
}

func isPrefetch(r *http.Request) bool {
	return strings.HasPrefix(r.Header.Get("Sec-Purpose"), "prefetch") ||
		r.Header.Get("Purpose") == "prefetch"
}

func newRedirectHandler(service *LinkService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.URL.Path, "/")

		var item Item
		var err error

		if isPrefetch(r) {
			item, err = service.Get(key)
		} else {
			item, err = service.GetAndRecordClick(key)
		}

		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, "Not found")
			return
		}

		http.Redirect(w, r, item.LongURL, http.StatusFound)
	}
}
