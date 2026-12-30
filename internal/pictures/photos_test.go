package pictures

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
)

func pngFile(test *testing.T, width, height int) []byte {
	test.Helper()
	picture := image.NewGray(image.Rect(0, 0, width, height))
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, picture); err != nil {
		test.Fatal(err)
	}
	return buffer.Bytes()
}

func TestPhotoLoader(test *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/large":
			writer.Write(pngFile(test, 3000, 1500))
		case "/small":
			writer.Write(pngFile(test, 400, 300))
		case "/icon":
			writer.Write(pngFile(test, 64, 64))
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	load := photoLoaderWith(server.Client())

	for _, item := range []struct {
		image, thumbnail string
		width, height    int
	}{
		{"/large", "", 1024, 512},
		{"/gone", "/small", 400, 300},
		{"/icon", "", 0, 0},
	} {
		photo := WebPhoto{Image: server.URL + item.image}
		if item.thumbnail != "" {
			photo.Thumbnail = server.URL + item.thumbnail
		}
		file, err := load(context.Background(), photo)
		if item.width == 0 {
			if err == nil {
				test.Errorf("%s: no error", item.image)
			}
			continue
		}
		if err != nil {
			test.Fatal(err)
		}
		size, err := jpeg.DecodeConfig(bytes.NewReader(file))
		if err != nil || size.Width != item.width || size.Height != item.height {
			test.Errorf("%s: %dx%d, %v", item.image, size.Width, size.Height, err)
		}
	}

	// The real loader does not enter the network of the server.
	if _, err := newPhotoLoader()(context.Background(), WebPhoto{Image: server.URL + "/small"}); err == nil {
		test.Error("a local address was loaded")
	}
}

func TestPublicOnly(test *testing.T) {
	for address, public := range map[string]bool{
		"93.184.216.34:443": true, "[2606:4700::1111]:80": true,
		"93.184.216.34:22": false, "127.0.0.1:80": false, "10.1.2.3:443": false, "169.254.169.254:80": false,
		"100.64.0.1:80": false, "[::1]:443": false, "[fd12::1]:443": false, "[::ffff:10.0.0.1]:80": false,
	} {
		if err := publicOnly("tcp", address, nil); (err == nil) != public {
			test.Errorf("%s: %v", address, err)
		}
	}
}
