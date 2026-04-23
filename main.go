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
	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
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

type LinkData struct {
	LongURL   string    `json:"long_url"`
	Clicks    int       `json:"clicks"`
	CreatedAt time.Time `json:"created_at"`
}

var (
	urls = make(map[string]*LinkData)
	mtx  sync.Mutex
	db   = "links.json"
	host = "localhost:8080"
)

func main() {
	clipboard.Init()
	f, _ := os.ReadFile(db)
	json.Unmarshal(f, &urls)

	go http.ListenAndServe(":8080", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		short := r.URL.Path[1:]
		mtx.Lock()
		defer mtx.Unlock()
		if d, ok := urls[short]; ok {
			d.Clicks++
			js, _ := json.MarshalIndent(urls, "", "  ")
			os.WriteFile(db, js, 0644)
			http.Redirect(w, r, d.LongURL, 302)
			return
		}
		fmt.Fprint(w, "Not found")
	}))

	go func() {
		w := new(app.Window)
		w.Option(app.Title("Shortener"), app.Size(unit.Dp(450), unit.Dp(750)))
		run(w)
		os.Exit(0)
	}()
	app.Main()
}

func run(w *app.Window) {
	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	red := color.NRGBA{R: 220, A: 255}

	var (
		uIn, aIn            widget.Editor
		btn, cBtn, uCk, aCk widget.Clickable
		res                 string
		qrImg               paint.ImageOp
		showQR, isErr       bool
		cMsg                = "Copy"
		ops                 op.Ops
		list                layout.List
	)
	uIn.SingleLine, uIn.Submit, aIn.SingleLine, aIn.Submit = true, true, true, true
	list.Axis = layout.Vertical

	for {
		e := w.Event()
		switch e := e.(type) {
		case app.DestroyEvent:
			return
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			paint.Fill(gtx.Ops, color.NRGBA{R: 5, G: 5, B: 5, A: 255})

			do := func() {
				u, a := strings.TrimSpace(uIn.Text()), strings.TrimSpace(aIn.Text())
				if u == "" {
					res, isErr, showQR = "Ошибка: введи ссылку", true, false
					return
				}
				if !strings.HasPrefix(u, "http") {
					u = "https://" + u
				}
				parsed, err := url.ParseRequestURI(u)
				if err != nil || !strings.Contains(parsed.Host, ".") {
					res, isErr, showQR = "Ошибка: некорректный URL", true, false
					return
				}
				s := a
				if s == "" {
					s = fmt.Sprintf("%x", rand.New(rand.NewSource(time.Now().UnixNano())).Int31())[:4]
				}
				mtx.Lock()
				urls[s] = &LinkData{LongURL: u, CreatedAt: time.Now()}
				js, _ := json.MarshalIndent(urls, "", "  ")
				os.WriteFile(db, js, 0644)
				mtx.Unlock()
				res, isErr, showQR = "http://"+host+"/"+s, false, true
				q, _ := qrcode.New(res, qrcode.Medium)
				q.DisableBorder = true
				qrImg = paint.NewImageOp(q.Image(512))
				qrImg.Filter = paint.FilterNearest
				uIn.SetText("")
				aIn.SetText("")
				gtx.Execute(key.FocusCmd{})
			}

			for {
				ev, ok := uIn.Update(gtx)
				if !ok {
					break
				}
				if _, ok := ev.(widget.SubmitEvent); ok {
					do()
				}
			}
			for {
				ev, ok := aIn.Update(gtx)
				if !ok {
					break
				}
				if _, ok := ev.(widget.SubmitEvent); ok {
					do()
				}
			}

			if btn.Clicked(gtx) {
				do()
			}
			if cBtn.Clicked(gtx) {
				clipboard.Write(clipboard.FmtText, []byte(res))
				cMsg = "Copied"
				time.AfterFunc(2*time.Second, func() { cMsg = "Copy"; w.Invalidate() })
			}

			layout.UniformInset(unit.Dp(30)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						t := material.H4(th, "Shortener")
						t.Color, t.Font.Weight = red, font.Bold
						return t.Layout(gtx)
					}),
					layout.Rigid(layout.Spacer{Height: 30}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return draw(gtx, th, &uIn, "Ссылка", &uCk)
					}),
					layout.Rigid(layout.Spacer{Height: 15}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return draw(gtx, th, &aIn, "Свой путь (опционально)", &aCk)
					}),
					layout.Rigid(layout.Spacer{Height: 25}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						b := material.Button(th, &btn, "Сократить")
						b.Background = red
						return b.Layout(gtx)
					}),
					layout.Rigid(layout.Spacer{Height: 30}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if res == "" {
							return layout.Dimensions{}
						}
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								l := material.Body1(th, res)
								l.Color = color.NRGBA{255, 255, 255, 255}
								if isErr {
									l.Color = red
								}
								return l.Layout(gtx)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if isErr {
									return layout.Dimensions{}
								}
								b := material.Button(th, &cBtn, cMsg)
								b.Background = color.NRGBA{R: 40, G: 40, B: 40, A: 255}
								if cMsg == "Copied" {
									b.Background = color.NRGBA{G: 150, A: 255}
								}
								return b.Layout(gtx)
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !showQR {
							return layout.Dimensions{}
						}
						return layout.Inset{Top: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								s := gtx.Dp(230)
								gtx.Constraints.Min, gtx.Constraints.Max = image.Pt(s, s), image.Pt(s, s)
								return layout.Stack{Alignment: layout.Center}.Layout(gtx,
									layout.Expanded(func(gtx layout.Context) layout.Dimensions {
										defer clip.RRect{Rect: image.Rect(0, 0, s, s), NE: 16, NW: 16, SE: 16, SW: 16}.Push(gtx.Ops).Pop()
										paint.Fill(gtx.Ops, color.NRGBA{255, 255, 255, 255})
										return layout.Dimensions{Size: gtx.Constraints.Min}
									}),
									layout.Stacked(func(gtx layout.Context) layout.Dimensions {
										return layout.UniformInset(unit.Dp(22)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											img := widget.Image{Src: qrImg, Fit: widget.Contain}
											return img.Layout(gtx)
										})
									}),
								)
							})
						})
					}),
					layout.Rigid(layout.Spacer{Height: 30}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						t := material.H6(th, "История")
						t.Color = red
						return t.Layout(gtx)
					}),
					layout.Rigid(layout.Spacer{Height: 10}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						var ks []string
						mtx.Lock()
						for k := range urls {
							ks = append(ks, k)
						}
						sort.Slice(ks, func(i, j int) bool { return urls[ks[i]].CreatedAt.After(urls[ks[j]].CreatedAt) })
						d := list.Layout(gtx, len(ks), func(gtx layout.Context, i int) layout.Dimensions {
							return layout.Inset{Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								c := material.Body2(th, fmt.Sprintf("/%s  →  %d кликов", ks[i], urls[ks[i]].Clicks))
								c.Color = color.NRGBA{255, 255, 255, 255}
								return c.Layout(gtx)
							})
						})
						mtx.Unlock()
						return d
					}),
				)
			})
			e.Frame(gtx.Ops)
		}
	}
}

func draw(gtx layout.Context, th *material.Theme, ed *widget.Editor, hint string, clk *widget.Clickable) layout.Dimensions {
	if clk.Clicked(gtx) {
		gtx.Execute(key.FocusCmd{Tag: ed})
	}
	gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = gtx.Dp(45), gtx.Dp(45)
	return layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			pointer.CursorText.Add(gtx.Ops)
			defer clip.RRect{Rect: image.Rect(0, 0, gtx.Constraints.Max.X, 45), NE: 4, NW: 4, SE: 4, SW: 4}.Push(gtx.Ops).Pop()
			paint.Fill(gtx.Ops, color.NRGBA{R: 25, G: 25, B: 25, A: 255})
			return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{Size: gtx.Constraints.Max} })
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(12).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				e := material.Editor(th, ed, hint)
				e.Color, e.HintColor = color.NRGBA{255, 255, 255, 255}, color.NRGBA{120, 120, 120, 255}
				return e.Layout(gtx)
			})
		}),
	)
}
