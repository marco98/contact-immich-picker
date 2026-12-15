package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

var httpc = &http.Client{Timeout: 60 * time.Second}

type Immich struct {
	URL string
	Key string
}

type Face struct {
	X1     float64 `json:"boundingBoxX1"`
	Y1     float64 `json:"boundingBoxY1"`
	X2     float64 `json:"boundingBoxX2"`
	Y2     float64 `json:"boundingBoxY2"`
	W      float64 `json:"imageWidth"`
	H      float64 `json:"imageHeight"`
	Person *struct {
		ID string `json:"id"`
	} `json:"person"`
}

func (im *Immich) do(method, path string, body any) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, strings.TrimRight(im.URL, "/")+"/api"+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-api-key", im.Key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("immich %s %s: %s", method, path, resp.Status)
	}
	return b, nil
}

type Person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SearchPersons returns all Immich persons whose name contains name.
func (im *Immich) SearchPersons(name string) ([]Person, error) {
	b, err := im.do("GET", "/search/person?name="+url.QueryEscape(name), nil)
	if err != nil {
		return nil, err
	}
	var people []Person
	return people, json.Unmarshal(b, &people)
}

func (im *Immich) PersonImage(personID string) (image.Image, error) {
	b, err := im.do("GET", "/people/"+url.PathEscape(personID)+"/thumbnail", nil)
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	return img, err
}

// ponytail: first 250 assets only, no paging
func (im *Immich) PersonAssets(personIDs []string) ([]string, error) {
	b, err := im.do("POST", "/search/metadata", map[string]any{"personIds": personIDs, "size": 250})
	if err != nil {
		return nil, err
	}
	var res struct {
		Assets struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(b, &res); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(res.Assets.Items))
	for _, a := range res.Assets.Items {
		ids = append(ids, a.ID)
	}
	return ids, nil
}

// setAvatar crops the photo to the contact's face and saves it as the contact's PHOTO.
func setAvatar(cd *CardDAV, im *Immich, c Contact, assetID string, personIDs []string) error {
	img, err := im.Image(assetID, "preview")
	if err != nil {
		return err
	}
	faces, err := im.Faces(assetID)
	if err != nil {
		return err
	}
	jpg, err := avatar(img, faces, personIDs)
	if err != nil {
		return err
	}
	return cd.SetPhoto(c, jpg)
}

func (im *Immich) Faces(assetID string) ([]Face, error) {
	b, err := im.do("GET", "/faces?id="+url.QueryEscape(assetID), nil)
	if err != nil {
		return nil, err
	}
	var fs []Face
	return fs, json.Unmarshal(b, &fs)
}

func (im *Immich) Image(assetID, size string) (image.Image, error) {
	b, err := im.do("GET", "/assets/"+url.PathEscape(assetID)+"/thumbnail?size="+size, nil)
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	return img, err
}

// avatar crops to the face of one of personIDs (centre square if none is found)
// and returns a 256px JPEG.
// ponytail: crop is clipped at the image edge, so it can be non-square there.
func avatar(img image.Image, faces []Face, personIDs []string) ([]byte, error) {
	b := img.Bounds()
	cx := float64(b.Min.X) + float64(b.Dx())/2
	cy := float64(b.Min.Y) + float64(b.Dy())/2
	side := math.Min(float64(b.Dx()), float64(b.Dy()))
	for _, f := range faces {
		if f.Person == nil || !slices.Contains(personIDs, f.Person.ID) {
			continue
		}
		sx := float64(b.Dx()) / f.W
		sy := float64(b.Dy()) / f.H
		cx = float64(b.Min.X) + (f.X1+f.X2)/2*sx
		cy = float64(b.Min.Y) + (f.Y1+f.Y2)/2*sy
		side = math.Max((f.X2-f.X1)*sx, (f.Y2-f.Y1)*sy) * 1.8
		break
	}
	r := image.Rect(int(cx-side/2), int(cy-side/2), int(cx+side/2), int(cy+side/2)).Intersect(b)

	dst := image.NewRGBA(image.Rect(0, 0, 256, 256))
	xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, r, xdraw.Over, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 90}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
