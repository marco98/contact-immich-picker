package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gioui.org/app"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

type config struct {
	CardDAVURL  string `json:"carddav_url"`
	CardDAVUser string `json:"carddav_user"`
	CardDAVPass string `json:"carddav_pass"`
	ImmichURL   string `json:"immich_url"`
	ImmichKey   string `json:"immich_key"`
}

func configPath() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "contact-immich-picker", "config.json"), nil
}

func loadConfig() config {
	var c config
	p, err := configPath()
	if err != nil {
		return c
	}
	if b, err := os.ReadFile(p); err == nil {
		if json.Unmarshal(b, &c) != nil {
			return config{}
		}
	}
	return c
}

func (c config) save() error {
	p, err := configPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o600)
}

var (
	colBg          = color.NRGBA{0xF1, 0xF5, 0xF9, 0xFF}
	colSurface     = color.NRGBA{0xFF, 0xFF, 0xFF, 0xFF}
	colAccent      = color.NRGBA{0x25, 0x63, 0xEB, 0xFF}
	colSelect      = color.NRGBA{0xDB, 0xEA, 0xFE, 0xFF}
	colText        = color.NRGBA{0x1E, 0x29, 0x3B, 0xFF}
	colMuted       = color.NRGBA{0x64, 0x74, 0x8B, 0xFF}
	colPlaceholder = color.NRGBA{0xE2, 0xE8, 0xF0, 0xFF}
)

var settingLabels = []string{"CardDAV addressbook URL", "CardDAV user", "CardDAV password", "Immich URL", "Immich API key"}

type photo struct {
	id      string
	img     paint.ImageOp
	preview paint.ImageOp
	btn     widget.Clickable
}

type person struct {
	ID   string
	Name string
	img  paint.ImageOp
	btn  widget.Clickable
}

type gioUI struct {
	w   *app.Window
	th  *material.Theme
	mu  sync.Mutex // guards state shared with background goroutines
	cfg config

	settingsMode       bool
	fields             [5]widget.Editor
	saveBtn, cancelBtn widget.Clickable
	settingsBtn        widget.Clickable
	reloadBtn          widget.Clickable
	onlyMissing        widget.Bool
	contactQuery       widget.Editor
	contactList        layout.List
	contacts           []Contact
	shown              []Contact
	contactBtns        []widget.Clickable
	contactImgs        map[string]paint.ImageOp

	personQuery widget.Editor
	searchBtn   widget.Clickable
	personList  layout.List
	persons     []*person
	selectedIDs []string

	status    string
	current   Contact
	gen       int
	photos    []*photo
	photoList layout.List

	pendingPhoto *photo
	confirmYes   widget.Clickable
	confirmNo    widget.Clickable
}

func main() {
	go func() {
		g := &gioUI{th: material.NewTheme(), cfg: loadConfig()}
		g.th.Bg = colSurface
		g.th.Fg = colText
		g.th.ContrastBg = colAccent
		g.th.ContrastFg = colSurface
		g.onlyMissing.Value = true
		g.contactList.Axis = layout.Vertical
		g.photoList.Axis = layout.Vertical
		g.personList.Axis = layout.Horizontal
		g.contactQuery.SingleLine = true
		g.personQuery.SingleLine = true
		g.personQuery.Submit = true
		for i := range g.fields {
			g.fields[i].SingleLine = true
		}
		g.fields[2].Mask = '•'
		g.fields[4].Mask = '•'

		g.w = new(app.Window)
		g.w.Option(app.Title("Contact Immich Picker"), app.Size(unit.Dp(1200), unit.Dp(760)))

		if g.cfg.CardDAVURL == "" {
			g.openSettings()
		} else {
			g.loadContacts()
		}
		for {
			switch e := g.w.Event().(type) {
			case app.DestroyEvent:
				os.Exit(0)
			case app.FrameEvent:
				var ops op.Ops
				gtx := app.NewContext(&ops, e)
				g.mu.Lock()
				g.layout(gtx)
				g.mu.Unlock()
				e.Frame(gtx.Ops)
			}
		}
	}()
	app.Main()
}

// update runs f under the state lock from a background goroutine and redraws.
func (g *gioUI) update(f func()) {
	g.mu.Lock()
	f()
	g.mu.Unlock()
	g.w.Invalidate()
}

func (g *gioUI) carddav() *CardDAV {
	return &CardDAV{URL: g.cfg.CardDAVURL, User: g.cfg.CardDAVUser, Pass: g.cfg.CardDAVPass}
}

func (g *gioUI) immich() *Immich {
	return &Immich{URL: g.cfg.ImmichURL, Key: g.cfg.ImmichKey}
}

func (g *gioUI) openSettings() {
	g.settingsMode = true
	vals := []string{g.cfg.CardDAVURL, g.cfg.CardDAVUser, g.cfg.CardDAVPass, g.cfg.ImmichURL, g.cfg.ImmichKey}
	for i := range g.fields {
		g.fields[i].SetText(vals[i])
	}
}

func (g *gioUI) loadContacts() {
	g.status = "Loading contacts…"
	cd := g.carddav()
	go func() {
		cs, err := cd.List()
		g.update(func() {
			if err != nil {
				g.status = err.Error()
				return
			}
			g.contacts = cs
			g.contactImgs = make(map[string]paint.ImageOp)
			for _, c := range cs {
				if c.Photo != nil {
					g.contactImgs[c.Href] = paint.NewImageOp(c.Photo)
				}
			}
			g.applyFilter()
			g.status = fmt.Sprintf("%d contacts loaded", len(cs))
		})
	}()
}

func (g *gioUI) applyFilter() {
	query := strings.ToLower(strings.TrimSpace(g.contactQuery.Text()))
	g.shown = nil
	for _, c := range g.contacts {
		if g.onlyMissing.Value && c.HasPhoto {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(c.Name), query) {
			continue
		}
		g.shown = append(g.shown, c)
	}
	g.contactBtns = make([]widget.Clickable, len(g.shown))
}

func (g *gioUI) selectContact(c Contact) {
	g.current = c
	g.personQuery.SetText(c.Name)
	g.searchPersons(c.Name)
}

// searchPersons lists Immich persons matching q. An exact name match is loaded right away.
func (g *gioUI) searchPersons(q string) {
	q = strings.TrimSpace(q)
	if q == "" {
		return
	}
	g.gen++
	gen := g.gen
	g.persons = nil
	g.photos = nil
	g.pendingPhoto = nil
	g.selectedIDs = nil
	g.status = "Searching Immich…"
	im := g.immich()
	go func() {
		found, err := im.SearchPersons(q)
		g.update(func() {
			if gen != g.gen {
				return
			}
			if err != nil {
				g.status = err.Error()
				return
			}
			var exact []string
			for _, p := range found {
				pe := &person{ID: p.ID, Name: p.Name}
				g.persons = append(g.persons, pe)
				if strings.EqualFold(p.Name, q) {
					exact = append(exact, p.ID)
				}
				go g.loadPersonImage(im, pe)
			}
			switch {
			case len(found) == 0:
				g.status = fmt.Sprintf("No Immich person matches %q", q)
			case len(exact) == 0:
				g.status = fmt.Sprintf("No exact match for %q, pick a person below", q)
			default:
				g.loadPhotos(gen, exact)
			}
		})
	}()
}

// loadPhotos shows the photos of personIDs. Call with the state lock held.
func (g *gioUI) loadPhotos(gen int, personIDs []string) {
	g.selectedIDs = personIDs
	g.photos = nil
	g.pendingPhoto = nil
	g.status = "Loading photos…"
	im := g.immich()
	go func() {
		assets, err := im.PersonAssets(personIDs)
		g.update(func() {
			if gen != g.gen {
				return
			}
			if err != nil {
				g.status = err.Error()
				return
			}
			g.status = fmt.Sprintf("%d photos", len(assets))
			g.photos = make([]*photo, len(assets))
			for i, id := range assets {
				g.photos[i] = &photo{id: id}
				go g.loadThumb(im, g.photos[i])
			}
		})
	}()
}

// ponytail: unthrottled, one request per photo. Add a semaphore if Immich chokes.
func (g *gioUI) loadThumb(im *Immich, p *photo) {
	img, err := im.Image(p.id, "thumbnail")
	if err != nil {
		return
	}
	g.update(func() { p.img = paint.NewImageOp(img) })
}

func (g *gioUI) loadPersonImage(im *Immich, pe *person) {
	img, err := im.PersonImage(pe.ID)
	if err != nil {
		return
	}
	g.update(func() { pe.img = paint.NewImageOp(img) })
}

func (g *gioUI) saveAvatar(assetID string) {
	c, ids := g.current, g.selectedIDs
	cd, im := g.carddav(), g.immich()
	g.status = "Saving…"
	go func() {
		err := setAvatar(cd, im, c, assetID, ids)
		g.update(func() {
			if err != nil {
				g.status = err.Error()
				return
			}
			g.status = "Saved photo for " + c.Name
			g.loadContacts()
		})
	}()
}

func (g *gioUI) layout(gtx layout.Context) layout.Dimensions {
	paint.Fill(gtx.Ops, colBg)
	return layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if g.settingsMode {
			return g.layoutSettings(gtx)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(g.layoutHeader),
			layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Flexed(1, g.layoutLeft),
					layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
					layout.Flexed(2, g.layoutRight),
				)
			}),
		)
	})
}

func (g *gioUI) layoutHeader(gtx layout.Context) layout.Dimensions {
	if g.settingsBtn.Clicked(gtx) {
		g.openSettings()
	}
	if g.reloadBtn.Clicked(gtx) {
		g.loadContacts()
	}
	return cardAt(gtx, colSurface, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, material.H5(g.th, "Contact Immich Picker").Layout),
			layout.Rigid(material.Button(g.th, &g.reloadBtn, "Reload").Layout),
			layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
			layout.Rigid(material.Button(g.th, &g.settingsBtn, "Settings").Layout),
		)
	})
}

func (g *gioUI) layoutSettings(gtx layout.Context) layout.Dimensions {
	if g.saveBtn.Clicked(gtx) {
		g.cfg = config{
			CardDAVURL:  strings.TrimSpace(g.fields[0].Text()),
			CardDAVUser: g.fields[1].Text(),
			CardDAVPass: g.fields[2].Text(),
			ImmichURL:   strings.TrimRight(strings.TrimSpace(g.fields[3].Text()), "/"),
			ImmichKey:   strings.TrimSpace(g.fields[4].Text()),
		}
		if err := g.cfg.save(); err != nil {
			g.status = err.Error()
		}
		g.settingsMode = false
		g.loadContacts()
	}
	if g.cancelBtn.Clicked(gtx) && g.cfg.CardDAVURL != "" {
		g.settingsMode = false
	}

	children := []layout.FlexChild{
		layout.Rigid(material.H5(g.th, "Settings").Layout),
		layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
	}
	for i := range g.fields {
		children = append(children,
			layout.Rigid(muted(g.th, settingLabels[i]).Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return cardAt(gtx, colSurface, material.Editor(g.th, &g.fields[i], "").Layout)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
		)
	}
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
			layout.Rigid(material.Button(g.th, &g.saveBtn, "Save").Layout),
			layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
			layout.Rigid(material.Button(g.th, &g.cancelBtn, "Cancel").Layout),
		)
	}))
	return cardAt(gtx, colSurface, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (g *gioUI) layoutLeft(gtx layout.Context) layout.Dimensions {
	for {
		ev, ok := g.contactQuery.Update(gtx)
		if !ok {
			break
		}
		if _, changed := ev.(widget.ChangeEvent); changed {
			g.applyFilter()
		}
	}
	if g.onlyMissing.Update(gtx) {
		g.applyFilter()
	}
	return cardAt(gtx, colSurface, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return material.Editor(g.th, &g.contactQuery, "Search contacts").Layout(gtx)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
			layout.Rigid(material.CheckBox(g.th, &g.onlyMissing, "Only contacts without photo").Layout),
			layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
			layout.Rigid(muted(g.th, fmt.Sprintf("%d shown", len(g.shown))).Layout),
			layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return g.contactList.Layout(gtx, len(g.shown), g.contactItem)
			}),
		)
	})
}

func (g *gioUI) contactItem(gtx layout.Context, i int) layout.Dimensions {
	btn := &g.contactBtns[i]
	if btn.Clicked(gtx) {
		g.selectContact(g.shown[i])
	}
	c := g.shown[i]
	bg := colBg
	if c.Href == g.current.Href {
		bg = colSelect
	}
	return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return cardAt(gtx, bg, func(gtx layout.Context) layout.Dimensions {
				img := g.contactImgs[c.Href]
				return layout.Stack{}.Layout(gtx,
					layout.Stacked(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return thumb(gtx, g.th, img, 64, 12, initials(c.Name))
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(16)}.Layout),
							layout.Flexed(1, material.Body1(g.th, c.Name).Layout),
						)
					}),
					// Drawn over the row without taking up space, so only the photo grows on hover.
					layout.Stacked(func(gtx layout.Context) layout.Dimensions {
						if btn.Hovered() {
							t := op.Offset(image.Pt(-16, -16)).Push(gtx.Ops)
							thumb(gtx, g.th, img, 96, 16, initials(c.Name))
							t.Pop()
						}
						return layout.Dimensions{}
					}),
				)
			})
		})
	})
}

func (g *gioUI) layoutRight(gtx layout.Context) layout.Dimensions {
	if g.searchBtn.Clicked(gtx) {
		g.searchPersons(g.personQuery.Text())
	}
	for {
		ev, ok := g.personQuery.Update(gtx)
		if !ok {
			break
		}
		if _, submit := ev.(widget.SubmitEvent); submit {
			g.searchPersons(g.personQuery.Text())
		}
	}

	title := g.current.Name
	if title == "" {
		title = "Select a contact"
	}
	children := []layout.FlexChild{
		layout.Rigid(card(colSurface, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(material.H6(g.th, title).Layout),
				layout.Rigid(muted(g.th, g.status).Layout),
			)
		})),
		layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
		layout.Rigid(card(colSurface, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return material.Editor(g.th, &g.personQuery, "Search Immich people").Layout(gtx)
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
				layout.Rigid(material.Button(g.th, &g.searchBtn, "Search").Layout),
			)
		})),
		layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
		layout.Rigid(g.layoutPersons),
	}
	children = append(children, layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout))
	if g.pendingPhoto != nil {
		children = append(children, layout.Flexed(1, g.layoutPreview))
	} else {
		children = append(children, layout.Flexed(1, g.layoutPhotos))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (g *gioUI) layoutPersons(gtx layout.Context) layout.Dimensions {
	if len(g.persons) == 0 {
		return card(colSurface, muted(g.th, "No people loaded").Layout)(gtx)
	}
	gtx.Constraints.Max.Y = gtx.Dp(140)
	return g.personList.Layout(gtx, len(g.persons), g.personItem)
}

func (g *gioUI) personItem(gtx layout.Context, i int) layout.Dimensions {
	pe := g.persons[i]
	if pe.btn.Clicked(gtx) {
		g.gen++
		g.pendingPhoto = nil
		g.loadPhotos(g.gen, []string{pe.ID})
	}
	bg := colSurface
	for _, id := range g.selectedIDs {
		if id == pe.ID {
			bg = colSelect
		}
	}
	gtx.Constraints.Min.X = gtx.Dp(120)
	gtx.Constraints.Max.X = gtx.Dp(120)
	return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return pe.btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return cardAt(gtx, bg, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return thumb(gtx, g.th, pe.img, 72, 36, initials(pe.Name))
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
					layout.Rigid(material.Caption(g.th, pe.Name).Layout),
				)
			})
		})
	})
}

func (g *gioUI) layoutPreview(gtx layout.Context) layout.Dimensions {
	p := g.pendingPhoto
	if g.confirmYes.Clicked(gtx) {
		g.pendingPhoto = nil
		g.saveAvatar(p.id)
		return layout.Dimensions{}
	}
	if g.confirmNo.Clicked(gtx) {
		g.pendingPhoto = nil
		return layout.Dimensions{}
	}
	return cardAt(gtx, colSurface, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(material.H6(g.th, "Use this photo for "+g.current.Name+"?").Layout),
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if p.preview.Size() == (image.Point{}) {
					return muted(g.th, "Loading preview…").Layout(gtx)
				}
				return widget.Image{Src: p.preview, Fit: widget.Contain}.Layout(gtx)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Rigid(material.Button(g.th, &g.confirmYes, "Yes, use it").Layout),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Rigid(material.Button(g.th, &g.confirmNo, "Cancel").Layout),
				)
			}),
		)
	})
}

func (g *gioUI) loadPreview(im *Immich, p *photo) {
	img, err := im.Image(p.id, "preview")
	if err != nil {
		return
	}
	g.update(func() { p.preview = paint.NewImageOp(img) })
}

const photoCols = 4

func (g *gioUI) layoutPhotos(gtx layout.Context) layout.Dimensions {
	rows := (len(g.photos) + photoCols - 1) / photoCols
	return g.photoList.Layout(gtx, rows, g.photoRow)
}

func (g *gioUI) photoRow(gtx layout.Context, row int) layout.Dimensions {
	children := make([]layout.FlexChild, 0, photoCols)
	for c := 0; c < photoCols && row*photoCols+c < len(g.photos); c++ {
		p := g.photos[row*photoCols+c]
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return g.photoCell(gtx, p)
		}))
	}
	return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, children...)
	})
}

func (g *gioUI) photoCell(gtx layout.Context, p *photo) layout.Dimensions {
	if p.btn.Clicked(gtx) {
		g.pendingPhoto = p
		if p.preview.Size() == (image.Point{}) {
			go g.loadPreview(g.immich(), p)
		}
	}
	return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return p.btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return thumb(gtx, g.th, p.img, 150, 10, "…")
		})
	})
}

func card(bg color.NRGBA, w layout.Widget) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Stack{}.Layout(gtx,
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				rect := image.Rectangle{Max: gtx.Constraints.Min}
				defer clip.UniformRRect(rect, gtx.Dp(10)).Push(gtx.Ops).Pop()
				paint.Fill(gtx.Ops, bg)
				return layout.Dimensions{Size: rect.Max}
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(12)).Layout(gtx, w)
			}),
		)
	}
}

func thumb(gtx layout.Context, th *material.Theme, img paint.ImageOp, size, radius int, label string) layout.Dimensions {
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = gtx.Constraints.Min
	rect := image.Rectangle{Max: image.Pt(size, size)}
	defer clip.UniformRRect(rect, radius).Push(gtx.Ops).Pop()
	if img.Size() == (image.Point{}) {
		paint.Fill(gtx.Ops, colPlaceholder)
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			l := material.Label(th, unit.Sp(size/3), label)
			l.Color = colMuted
			return l.Layout(gtx)
		})
	}
	return widget.Image{Src: img, Fit: widget.Cover}.Layout(gtx)
}

func initials(name string) string {
	var s string
	for i, w := range strings.Fields(name) {
		if i == 2 {
			break
		}
		s += string([]rune(w)[0])
	}
	return strings.ToUpper(s)
}

func muted(th *material.Theme, txt string) material.LabelStyle {
	l := material.Body2(th, txt)
	l.Color = colMuted
	return l
}

func cardAt(gtx layout.Context, bg color.NRGBA, w layout.Widget) layout.Dimensions {
	return card(bg, w)(gtx)
}
