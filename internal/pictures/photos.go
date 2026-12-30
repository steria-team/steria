package pictures

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

const (
	photoTimeout  = 10 * time.Second
	photoMaxBytes = 12 << 20
	// Unpacked, a photo takes up to four bytes per pixel.
	photoMaxPixels = 25_000_000
	// Enough to see the details of a facade, and cheap to study.
	photoSide = 1024
	// Anything smaller shows too little.
	photoMinSide = 200
	// Generic on purpose: names neither the project nor its owner.
	photoUserAgent = "building-photo-reader/1.0"
)

// One at a time: a large photo takes a lot of memory while it is unpacked.
var unpacking = make(chan struct{}, 1)

// newPhotoLoader loads photos that a web search found. They can be anywhere, so
// it refuses addresses inside the network of the server.
func newPhotoLoader() photoLoader {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: publicOnly}
	return photoLoaderWith(&http.Client{
		Timeout:   photoTimeout,
		Transport: &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 5 * time.Second},
	})
}

func photoLoaderWith(client *http.Client) photoLoader {
	return func(ctx context.Context, photo WebPhoto) ([]byte, error) {
		err := errors.New("no address")
		for _, address := range []string{photo.Image, photo.Thumbnail} {
			if address == "" {
				continue
			}
			var file []byte
			if file, err = loadPhoto(ctx, client, address); err == nil {
				return file, nil
			}
		}
		return nil, err
	}
}

var carrierNetwork = netip.MustParsePrefix("100.64.0.0/10")

// publicOnly sees the address after the name was resolved, for redirects too.
func publicOnly(_, address string, _ syscall.RawConn) error {
	target, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	ip := target.Addr().Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || carrierNetwork.Contains(ip) ||
		target.Port() != 80 && target.Port() != 443 {
		return fmt.Errorf("%s is not a public web server", address)
	}
	return nil
}

func loadPhoto(ctx context.Context, client *http.Client, address string) ([]byte, error) {
	target, err := url.Parse(address)
	if err != nil {
		return nil, err
	}
	if target.Scheme == "" {
		target.Scheme = "https"
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", photoUserAgent)
	if target.Scheme == "https" && (target.Hostname() == "upload.wikimedia.org" || target.Hostname() == "thumb.wikimedia.org") {
		copy := *client
		copy.CheckRedirect = func(r *http.Request, via []*http.Request) error {
			if len(via) >= 4 || r.URL.Scheme != "https" || (r.URL.Hostname() != "upload.wikimedia.org" && r.URL.Hostname() != "thumb.wikimedia.org") || r.URL.Port() != "" || r.URL.User != nil || !strings.HasPrefix(r.URL.Path, "/wikipedia/commons/") || r.URL.Hostname() == "thumb.wikimedia.org" && !strings.HasPrefix(r.URL.Path, "/wikipedia/commons/thumb/") {
				return errors.New("restricted Commons redirect")
			}
			return nil
		}
		client = &copy
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, photoMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > photoMaxBytes {
		return nil, errors.New("photo is too large")
	}
	return shrink(data)
}

// shrink returns a JPEG file with sides of up to photoSide.
func shrink(data []byte) ([]byte, error) {
	size, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if min(size.Width, size.Height) < photoMinSide || size.Width > photoMaxPixels/size.Height {
		return nil, fmt.Errorf("unsuitable size %dx%d", size.Width, size.Height)
	}
	unpacking <- struct{}{}
	defer func() { <-unpacking }()
	photo, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	bounds := photo.Bounds()
	longest := max(bounds.Dx(), bounds.Dy())
	if longest <= photoSide {
		return encode(photo)
	}
	small := image.NewRGBA(image.Rect(0, 0, max(1, bounds.Dx()*photoSide/longest), max(1, bounds.Dy()*photoSide/longest)))
	// The average of a few points hides the jagged edges well enough.
	const points = 3
	for y := range small.Rect.Dy() {
		for x := range small.Rect.Dx() {
			var red, green, blue uint32
			for i := range points * points {
				r, g, b, _ := photo.At(
					bounds.Min.X+(x*points+i%points)*bounds.Dx()/(small.Rect.Dx()*points),
					bounds.Min.Y+(y*points+i/points)*bounds.Dy()/(small.Rect.Dy()*points),
				).RGBA()
				red, green, blue = red+r>>8, green+g>>8, blue+b>>8
			}
			const all = points * points
			small.SetRGBA(x, y, color.RGBA{uint8(red / all), uint8(green / all), uint8(blue / all), 255})
		}
	}
	return encode(small)
}
