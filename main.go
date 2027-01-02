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

	"github.com/steria-team/steria/internal/aiauto"
	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/birds"
	"github.com/steria-team/steria/internal/citymap"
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
	drawings, err := newIllustrator()
	if drawings != nil {
		defer drawings.CloseAIExpenses()
	}
	if err != nil {
		// The rest of the server is of use without drawings.
		log.Printf("no drawings of houses: %v", err)
	}
	visitors, err := newVisitors(port)
	if err != nil {
		// Without the sign-in the drawings would be open to everyone.
		log.Printf("no drawings of houses: sign-in: %v", err)
		drawings = nil
	}
	// A nil *pictures.Service would not be a nil interface.
	var illustrator httpapi.Illustrator
	if drawings != nil {
		illustrator = drawings
		if visitors == nil {
			log.Print("no sign-in is set up: anyone can start a drawing")
		}
	}
	purposes, err := newPurposes(drawings)
	if err != nil {
		log.Printf("no searches for the purpose of houses: %v", err)
	}
	maps, mapErr := citymap.Load(os.Getenv("MAP_DATA_DIR"), index, os.Getenv("MAP_DATA_CACHE_DIR"))
	defer maps.Close()
	if os.Getenv("MAP_METROPOLISES_ENABLED") == "true" {
		if e := maps.EnableMetropolises(os.Getenv("MAP_DATA_DIR")); e != nil {
			log.Printf("metropolis packs unavailable: %v", e)
		}
	}
	if mapErr != nil {
		log.Printf("map snapshots unavailable: %v", mapErr)
	}
	if os.Getenv("MAP_OSM_ENRICHMENT_ENABLED") == "true" {
		if err := maps.EnableOSMEnrichment(os.Getenv("MAP_DATA_DIR")); err != nil {
			log.Printf("optional OSM enrichment unavailable: %v", err)
		}
	}
	// Reviewed metadata only under actual private mode and separate emergency gate; media is not fetched here.
	if httpapi.CuratedLandmarksConfigured() {
		if e := maps.EnableCuratedLandmarkPhotos(os.Getenv("MAP_DATA_DIR")); e != nil {
			log.Printf("curated landmarks unavailable: %v", e)
		}
	}
	if drawings != nil && visitors != nil && os.Getenv("MAP_RESEARCH_DIR") != "" {
		total, err := count("MAP_RESEARCH_PER_DAY", 20)
		if err != nil {
			return err
		}
		perUser, err := count("MAP_RESEARCH_PER_VISITOR", 3)
		if err != nil {
			return err
		}
		if err := maps.EnableFullResearch(os.Getenv("MAP_RESEARCH_DIR"), total, perUser, drawings.ResearchMapFeature); err != nil {
			log.Printf("map research disabled: %v", err)
		} else {
			pilot, err := strconv.Atoi(os.Getenv("MAP_MANAGED_RETRIEVAL_PILOT_LIMIT"))
			if err != nil || pilot < 1 || pilot > 10 {
				pilot = 0
			}
			maps.ConfigureManagedRetrievalPilot(drawings.ManagedRetrievalEnabled(), pilot)
			if os.Getenv("MAP_MOSCOW_RESEARCH_ENABLED") == "true" {
				limit, e := strconv.Atoi(os.Getenv("MAP_MOSCOW_RESEARCH_PILOT_LIMIT"))
				if e == nil && limit > 0 && limit <= 10 {
					maps.ConfigureMoscowResearch(drawings.EnableMoscowRetrieval(), limit)
				}
			}
			if os.Getenv("MAP_CITY_PURPOSE_ENABLED") == "true" {
				drawings.EnableCityPurposeResearch()
				maps.EnablePurposeSearch()
			}
		}
	}
	// Read-only versioned/licensed exact-building facts first. Attach even
	// if the paid provider or durable journal is disabled.
	maps.SetUnifiedFreeClaims(maps.OpenBuildingClaims)
	if dir := os.Getenv("MAP_RESEARCH_DIR"); dir != "" {
		configured := cardAutoConfigured()
		// Initial opt-in only seeds an absent journal. An owner pause already
		// recorded on disk is never overwritten by the shipped default.
		if g, e := aiauto.Open(dir, configured, configured); e == nil {
			maps.SetAutoAIGuard(g)
			if drawings != nil {
				drawings.SetAutoAIGuard(g)
			}
		} else {
			log.Print("automatic card budget unavailable")
		}
		if e := maps.EnableMskPhotoReview(os.Getenv("MAP_DATA_DIR"), dir); e != nil {
			log.Printf("Moscow photo review unavailable: %v", e)
		}
		perUser, e := count("MAP_UNIFIED_RESEARCH_PER_VISITOR", 5)
		if e != nil {
			return e
		}
		global, e := count("MAP_UNIFIED_RESEARCH_PER_DAY", 100)
		if e != nil {
			return e
		}
		budget, e := count("MAP_UNIFIED_RESEARCH_BUDGET_MILLI_RUB", 600000)
		if e != nil {
			return e
		}
		ownerBudget, e := count("MAP_UNIFIED_RESEARCH_OWNER_BUDGET_MILLI_RUB", 1000000)
		if e != nil {
			return e
		}
		maps.SetUnifiedOwnerBudget(ownerBudget)
		paid := os.Getenv("MAP_UNIFIED_BUILDING_RESEARCH_ENABLED") == "true"
		var provider citymap.UnifiedProvider
		if drawings != nil && visitors != nil {
			// Unified admission is dynamically gated by the mandatory
			// common provider journal. Its lock can become available after
			// a rolling deploy without any paid probe.
			maps.SetUnifiedPaidReady(drawings.AIExpenseReady)
			// Each additional host must pass operator rights review before being
			// configured. The reader rechecks robots and public URL for every page.
			hosts := strings.Split(os.Getenv("MAP_UNIFIED_RESEARCH_SOURCE_HOSTS"), ",")
			if drawings.EnableUnifiedBuildingResearch(hosts) {
				if paid {
					provider = drawings.ResearchUnifiedBuilding
				}
			} else {
				paid = false
				log.Print("unified paid research disabled: reviewed source hosts unavailable")
			}
			if drawings.UnifiedFreeReady() {
				maps.SetUnifiedFreeProvider(drawings.ResearchUnifiedFreeBuilding)
			}
		} else {
			paid = false
		}
		if e = maps.EnableUnifiedResearch(dir, perUser, global, budget, paid, provider); e != nil {
			log.Printf("unified research disabled: %v", e)
		}
	}
	if drawings != nil {
		if os.Getenv("MAP_NIGHT_EXPERIMENT_ENABLED") == "true" {
			drawings.SetApproximateReservation(maps.ReserveNightDrawing, maps.FinishNightDrawing, citymap.NightExperimentDeadline())
			drawings.SetGeometryCanaryStorageFailure(maps.FinishNightDrawingStorageFailure)
		}
		drawings.Resume(func(id, city, feature string) (houses.House, bool) {
			if houses.MapHouseID(id) {
				h, ok := maps.HouseByID(id)
				if !ok {
					h, ok = maps.ApproximateHouse(city, feature, id)
				}
				return h, ok
			}
			return index.ByID(id)
		})
	}

	birdGuide := birds.Open(os.Getenv)
	handler := httpapi.NewOwnerOnlyDefault(index, illustrator, newBiographer(illustrator), purposes, strings.TrimSpace(os.Getenv("ADMIN_CODE")), visitors, maps)
	server := &http.Server{
		Handler:           httpapi.WithBirds(handler, visitors, birdGuide),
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
	if visitors != nil && len(visitors.OwnerProviderNames()) == 1 && birdGuide.Settings().Available {
		runBirds, stopBirds := context.WithCancel(ctx)
		finished := make(chan struct{})
		go func() { defer close(finished); birdGuide.Run(runBirds) }()
		defer func() { stopBirds(); <-finished }()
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
func newIllustrator() (*pictures.Service, error) {
	key := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(os.Getenv("YANDEX_API_KEY")), "Api-Key "))
	folder := strings.TrimSpace(os.Getenv("YANDEX_FOLDER_ID"))
	dir := os.Getenv("PICTURES_DIR")
	if key == "" || folder == "" || dir == "" {
		return nil, errors.New("YANDEX_API_KEY, YANDEX_FOLDER_ID and PICTURES_DIR are not all set")
	}
	perDay, err := count("PICTURES_PER_DAY", 20)
	if err != nil {
		return nil, err
	}
	yandex := pictures.NewYandex(folder, key)
	// Production must never allow an unjournaled paid provider dispatch.
	// Keep cached pictures readable even if accounting initialization fails.
	yandex.RequireAIExpenseLedger(nil)
	service, err := pictures.NewService(dir, pictures.Cities["spb"], yandex, perDay)
	if err != nil {
		return nil, err
	}
	service.SetApproximateEnabled(os.Getenv("MAP_APPROXIMATE_ILLUSTRATION_ENABLED") == "true")
	service.SetGeometryCanaryEnabled(os.Getenv("MAP_NIGHT_GEOMETRY_CANARY_ENABLED") == "true")
	if os.Getenv("MAP_MANAGED_RETRIEVAL_ENABLED") == "true" {
		pilot, e := strconv.Atoi(os.Getenv("MAP_MANAGED_RETRIEVAL_PILOT_LIMIT"))
		if e != nil || pilot < 1 || pilot > 10 {
			log.Print("managed retrieval disabled: missing safe pilot cap")
		} else {
			if err := service.EnableManagedRetrieval(strings.Split(os.Getenv("MAP_MANAGED_RETRIEVAL_SOURCE_HOSTS"), ",")); err != nil {
				// Invalid beta configuration must not silently initiate another paid
				// workflow: keep legacy available and require an explicit config fix.
				log.Printf("managed retrieval beta disabled: %v", err)
			}
		}
	}
	if raw := os.Getenv("PICTURES_BETA_ENABLED"); raw != "" {
		enabled, err := strconv.ParseBool(raw)
		if err != nil {
			return nil, fmt.Errorf("PICTURES_BETA_ENABLED: %w", err)
		}
		service.SetBetaEnabled(enabled)
	}
	if !yandex.ConfigureAIExpenseLedger(dir) {
		log.Print("AI expense journal unavailable: paid provider dispatch disabled until ready")
	}
	log.Printf("houses are drawn, at most %d orders a day; beta enabled: %t", perDay, service.BetaEnabled())
	return service, nil
}

// newPurposes returns nil without drawings, whose settings it shares.
func newPurposes(drawings *pictures.Service) (httpapi.Purposes, error) {
	if drawings == nil {
		return nil, nil
	}
	perDay, err := count("PURPOSES_PER_DAY", 40)
	if err != nil {
		return nil, err
	}
	service, err := pictures.NewPurposeService(drawings, perDay)
	if err != nil {
		return nil, err
	}
	return service, nil
}

// newBiographer returns nil when there are no drawings: it works with the same
// AI, folder and statistics.
func newBiographer(illustrator httpapi.Illustrator) httpapi.Biographer {
	service, ok := illustrator.(*pictures.Service)
	if !ok {
		return nil
	}
	perDay, err := count("BIOGRAPHIES_PER_DAY", 50)
	if err != nil {
		log.Printf("no biographies of architects: %v", err)
		return nil
	}
	biographer, err := pictures.NewBiographer(service, perDay)
	if err != nil {
		log.Printf("no biographies of architects: %v", err)
		return nil
	}
	log.Printf("biographies of architects are written, at most %d a day", perDay)
	return biographer
}

// newVisitors returns nil when no provider of sign-in is set up.
func newVisitors(port string) (*auth.Service, error) {
	var providers []auth.Provider
	for _, one := range []struct {
		name   string
		create func(id, secret string) auth.Provider
	}{{"GOOGLE", auth.Google}, {"YANDEX", auth.Yandex}} {
		id := strings.TrimSpace(os.Getenv(one.name + "_CLIENT_ID"))
		secret := strings.TrimSpace(os.Getenv(one.name + "_CLIENT_SECRET"))
		if (id == "") != (secret == "") {
			return nil, fmt.Errorf("set both %s_CLIENT_ID and %[1]s_CLIENT_SECRET", one.name)
		}
		if id != "" {
			providers = append(providers, one.create(id, secret))
		}
	}
	if len(providers) == 0 {
		return nil, nil
	}
	perDay, err := count("PICTURES_PER_VISITOR", 5)
	if err != nil {
		return nil, err
	}
	// Railway sets its variable by itself.
	server := os.Getenv("PUBLIC_URL")
	if domain := os.Getenv("RAILWAY_PUBLIC_DOMAIN"); server == "" && domain != "" {
		server = "https://" + domain
	}
	if server == "" {
		server = "http://localhost:" + port
	}
	app := os.Getenv("APP_URL")
	if app == "" {
		app = "https://steria-team.github.io/steria-ui/"
	}
	callback := strings.TrimSuffix(server, "/") + httpapi.CallbackPath
	visitors, err := auth.New(providers, callback, app, perDay, os.Getenv("OWNER_YANDEX_LOGIN"))
	if err != nil {
		return nil, err
	}
	log.Printf("sign-in with %v, redirect address %s, at most %d drawings a day each", visitors.Providers(), callback, perDay)
	return visitors, nil
}

// count reads a setting that is a number of something.
// Single deployment gate for user-approved automatic card entry. The old
// staged flags may still be false in an existing environment; only an exact
// break-glass value disables the approved default, and private auth always wins.
func cardAutoConfigured() bool {
	return auth.OwnerOnlyEnabled() && os.Getenv("AUTO_AI_EMERGENCY_OFF") != "true"
}

func count(name string, normal int) (int, error) {
	text := os.Getenv(name)
	if text == "" {
		return normal, nil
	}
	number, err := strconv.Atoi(text)
	if err != nil || number < 0 {
		return 0, fmt.Errorf("invalid %s %q", name, text)
	}
	return number, nil
}
