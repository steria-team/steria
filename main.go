package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/httpapi"
	"github.com/steria-team/steria/internal/pictures"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	port := os.Getenv("PORT")
	if port == "" {
		port = "5000"
	}
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil || number == 0 {
		return fmt.Errorf("invalid PORT %q: expected 1..65535", port)
	}
	index, err := houses.Load()
	if err != nil {
		return fmt.Errorf("load houses: %w", err)
	}
	illustrator, err := newIllustrator()
	if err != nil {
		// The rest of the server is of use without drawings.
		log.Printf("no drawings of houses: %v", err)
	}
	server := &http.Server{
		Handler:           httpapi.New(index, illustrator, strings.TrimSpace(os.Getenv("ADMIN_CODE"))),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}
	listener, err := net.Listen("tcp", ":"+port)
	if err != nil {
		return err
	}
	log.Printf("Steria listening on %s", listener.Addr())
	stopped := make(chan error, 1)
	go func() {
		stopped <- server.Serve(listener)
	}()
	select {
	case err := <-stopped:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

// newIllustrator reads the settings of the drawings. Each one costs money, so
// their number per day is limited.
func newIllustrator() (httpapi.Illustrator, error) {
	key := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(os.Getenv("YANDEX_API_KEY")), "Api-Key "))
	folder := strings.TrimSpace(os.Getenv("YANDEX_FOLDER_ID"))
	dir := os.Getenv("PICTURES_DIR")
	if key == "" || folder == "" || dir == "" {
		return nil, errors.New("YANDEX_API_KEY, YANDEX_FOLDER_ID and PICTURES_DIR are not all set")
	}
	perDay := 20
	if text := os.Getenv("PICTURES_PER_DAY"); text != "" {
		number, err := strconv.Atoi(text)
		if err != nil || number < 0 {
			return nil, fmt.Errorf("invalid PICTURES_PER_DAY %q", text)
		}
		perDay = number
	}
	yandex := pictures.NewYandex(folder, key)
	service, err := pictures.NewService(dir, pictures.Cities["spb"], yandex, perDay)
	if err != nil {
		return nil, err
	}
	log.Printf("houses are drawn, at most %d a day", perDay)
	return service, nil
}
