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
	go func() {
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
				os.Exit(0)
			case app.FrameEvent:
				gtx := app.NewContext(&ops, e)
				a.events(gtx, w)
				paint.Fill(gtx.Ops, ColBg)
				a.draw(gtx)
				e.Frame(gtx.Ops)
			}
		}
	}()
	app.Main()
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
	return layout.UniformInset(unit.Dp(30)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				t := material.H4(a.th, "Shortener")
				t.Color = ColWhite
				return layout.Inset{Bottom: 25}.Layout(gtx, t.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.layoutInput(gtx, &a.uIn, "Ссылка", &a.uClk) }),
			layout.Rigid(layout.Spacer{Height: 15}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.layoutInput(gtx, &a.aIn, "Свой путь", &a.aClk)
			}),
			layout.Rigid(layout.Spacer{Height: 20}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				b := material.Button(a.th, &a.btn, "СОКРАТИТЬ")
				b.Background = ColRed
				return b.Layout(gtx)
			}),
			layout.Rigid(a.layoutRes),
			layout.Flexed(1, a.layoutHistory),
		)
	})
}

func (a *App) layoutInput(gtx layout.Context, ed *widget.Editor, hint string, clk *widget.Clickable) layout.Dimensions {
	if clk.Clicked(gtx) {
		gtx.Execute(key.FocusCmd{Tag: ed})
	}
	return layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			r := image.Rect(0, 0, gtx.Constraints.Max.X, gtx.Dp(45))
			paint.FillShape(gtx.Ops, ColInputBg, clip.RRect{Rect: r, NE: 4, NW: 4, SE: 4, SW: 4}.Op(gtx.Ops))
			return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{Size: r.Max} })
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(12).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				e := material.Editor(a.th, ed, hint)
				e.Color, e.HintColor = ColWhite, color.NRGBA{R: 120, G: 120, B: 120, A: 255}
				return e.Layout(gtx)
			})
		}),
	)
}

func (a *App) layoutRes(gtx layout.Context) layout.Dimensions {
	if a.res == "" {
		return layout.Dimensions{}
	}
	return layout.Inset{Top: 24}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						l := material.Body1(a.th, a.res)
						l.Color = ColWhite
						if a.isErr {
							l.Color = ColRed
						}
						return l.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if a.isErr {
							return layout.Dimensions{}
						}
						b := material.Button(a.th, &a.cBtn, a.copyMsg)
						b.Background = ColGray
						return b.Layout(gtx)
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if a.isErr {
					return layout.Dimensions{}
				}
				return layout.Inset{Top: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					sz := gtx.Dp(180)
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints = layout.Exact(image.Pt(sz, sz))
						paint.FillShape(gtx.Ops, ColWhite, clip.Rect{Max: gtx.Constraints.Min}.Op())
						return layout.UniformInset(8).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							a.qrImg.Filter = paint.FilterNearest
							return widget.Image{Src: a.qrImg, Fit: widget.Contain}.Layout(gtx)
						})
					})
				})
			}),
		)
	})
}

func (a *App) layoutHistory(gtx layout.Context) layout.Dimensions {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if len(a.keys) == 0 {
		return layout.Dimensions{}
	}
	return layout.Inset{Top: 30}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				l := material.Caption(a.th, "ИСТОРИЯ")
				l.Color = ColRed
				return layout.Inset{Bottom: 10}.Layout(gtx, l.Layout)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return a.list.Layout(gtx, len(a.keys), func(gtx layout.Context, i int) layout.Dimensions {
					k := a.keys[i]
					item := a.urls[k]
					return layout.Inset{Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								txt := material.Body2(a.th, fmt.Sprintf("/%s  •  %d clk", k, item.Clicks))
								txt.Color = ColWhite
								return txt.Layout(gtx)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								sz := gtx.Dp(28)
								gtx.Constraints = layout.Exact(image.Pt(sz, sz))
								bg := ColGray
								if item.DelBtn.Hovered() {
									bg = ColRed
								}
								return item.DelBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									paint.FillShape(gtx.Ops, bg, clip.RRect{Rect: image.Rect(0, 0, sz, sz), NE: 4, NW: 4, SE: 4, SW: 4}.Op(gtx.Ops))
									return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										ic := material.Caption(a.th, "✕")
										ic.Color = ColWhite
										return ic.Layout(gtx)
									})
								})
							}),
						)
					})
				})
			}),
		)
	})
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
	http.ListenAndServe(":8080", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		item, exists := a.urls[strings.TrimPrefix(r.URL.Path, "/")]
		if exists {
			item.Clicks++
			a.save()
			a.mu.Unlock()
			select {
			case a.wakeup <- struct{}{}:
			default:
			}
			http.Redirect(w, r, item.LongURL, http.StatusFound)
			return
		}
		a.mu.Unlock()
		fmt.Fprint(w, "Not found")
	}))
}
