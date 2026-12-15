package main

import (
	"bytes"
	"image"
	"image/jpeg"
	"strings"
	"testing"
)

func TestDisplayName(t *testing.T) {
	name, _ := parseVCard("BEGIN:VCARD\r\nFN:Dr. Max Mustermann\r\nN:Mustermann;Max;;Dr.;\r\nEND:VCARD\r\n")
	if name != "Max Mustermann" {
		t.Fatalf("name = %q", name)
	}
	name, _ = parseVCard("BEGIN:VCARD\r\nFN:Only Full\r\nEND:VCARD\r\n")
	if name != "Only Full" {
		t.Fatalf("fallback name = %q", name)
	}
}

func TestDecodePhoto(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	card := "BEGIN:VCARD\r\nVERSION:3.0\r\nFN:A B\r\nEND:VCARD\r\n"
	if decodePhoto(card) != nil {
		t.Fatal("photo found on card without PHOTO")
	}
	img := decodePhoto(setPhoto(card, buf.Bytes()))
	if img == nil || img.Bounds().Dx() != 4 {
		t.Fatalf("decoded photo = %v", img)
	}
}

func TestSetPhoto(t *testing.T) {
	card := "BEGIN:VCARD\r\nVERSION:3.0\r\nFN:Jürgen Müller-Long Name With Quite A Lot Of Characters\r\nPHOTO;ENCODING=b;TYPE=JPEG:old\r\nEND:VCARD\r\n"
	out := setPhoto(card, []byte("jpegdata"))

	name, hasPhoto := parseVCard(out)
	if !hasPhoto || !strings.HasPrefix(name, "Jürgen") {
		t.Fatalf("parse after setPhoto: name=%q hasPhoto=%v", name, hasPhoto)
	}
	if strings.Count(out, "PHOTO") != 1 || strings.Contains(out, "old") {
		t.Fatalf("old photo not replaced:\n%s", out)
	}
	for _, l := range strings.Split(out, "\r\n") {
		if len(l) > 75 {
			t.Fatalf("line not folded: %q", l)
		}
	}
}
