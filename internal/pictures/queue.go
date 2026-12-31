package pictures

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

const (
	// A drawing that was interrupted this often is given up: it may be what
	// stops the server, and each attempt costs money.
	maxTries = 3
	// How many drawings a user sees, and for how long.
	maxOrders = 50
	orderLife = 60 * 24 * time.Hour
	queueName = "queue.txt"
)

// queue is what a restart of the server must not lose. It has no names of the
// users, only the identifiers from the sign-in.
type queue struct {
	Edition string `json:"edition"`
	// Tries has the houses that are being drawn and how often each was begun.
	Tries map[string]int `json:"tries"`
	// InFlight is durably written before any paid operation. A restart must
	// not automatically replay an attempt whose completion is unknown.
	InFlight map[string]Stage `json:"in_flight"`
	// Orders are what each user has asked to draw, the newest first.
	Orders map[string][]order `json:"orders"`
}

type order struct {
	House     string    `json:"house"`
	At        time.Time `json:"at"`
	Variant   string    `json:"variant,omitempty"`
	City      string    `json:"city,omitempty"`
	FeatureID string    `json:"feature_id,omitempty"`
}

// Order is a drawing that a user has asked for, with what became of it.
type Order struct {
	House                    string
	At                       time.Time
	Variant, City, FeatureID string
	// Status is Ready, Drawing, Unknown or Failed.
	Status Status
	// Stage is set while it is being drawn.
	Stage Stage
}

// queueFile has another extension than the drawings, which a reset removes.
func (service *Service) queueFile() string {
	return filepath.Join(service.dir, queueName)
}

// loadQueue never fails: without the file only the lists of the users are lost.
func (service *Service) loadQueue() queue {
	var known queue
	saved, err := os.ReadFile(service.queueFile())
	if err == nil {
		err = json.Unmarshal(saved, &known)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("the queue of the drawings starts again: %v", err)
	}
	if err != nil || known.Edition != Edition {
		known = queue{Edition: Edition}
	}
	if known.Tries == nil {
		known.Tries = map[string]int{}
	}
	if known.InFlight == nil {
		known.InFlight = map[string]Stage{}
		// Old queues did not distinguish waiting from already-started paid work.
		for id := range known.Tries {
			known.InFlight[id] = Queued
		}
	}
	if known.Orders == nil {
		known.Orders = map[string][]order{}
	}
	return known
}

// saveQueue needs the mutex, like everything below that is not exported.
func (service *Service) saveQueue() error {
	data, err := json.MarshalIndent(service.queue, "", "  ")
	if err != nil {
		return err
	}
	return writeDurable(service.queueFile(), data)
}

// put moves the house to the top of the list of the user.
func (service *Service) put(user string, house houses.House) {
	if user == "" {
		return
	}
	oldest := service.now().Add(-orderLife)
	for one, orders := range service.queue.Orders {
		orders = slices.DeleteFunc(orders, func(order order) bool { return order.At.Before(oldest) })
		if len(orders) == 0 {
			delete(service.queue.Orders, one)
		} else {
			service.queue.Orders[one] = orders
		}
	}
	id := house.ID()
	orders := slices.DeleteFunc(service.queue.Orders[user], func(order order) bool { return order.House == id })
	orders = slices.Insert(orders, 0, order{House: id, At: service.now().UTC(), City: house.CityID, FeatureID: house.FeatureID})
	service.queue.Orders[user] = orders[:min(len(orders), maxOrders)]
}

// place finds the city and the contour of a house that somebody has ordered.
// The identifier alone does not lead to a map building without a photo.
func (service *Service) place(id string) (city, feature string) {
	for _, orders := range service.queue.Orders {
		for _, order := range orders {
			if order.House == id && order.FeatureID != "" {
				return order.City, order.FeatureID
			}
		}
	}
	return "", ""
}

// One row per house and no default pairing.
func (service *Service) putApproximate(user string, h houses.House) {
	service.put(user, h)
	orders := service.queue.Orders[user]
	if len(orders) > 0 && orders[0].House == h.ID() {
		orders[0].Variant = "approximate"
		service.queue.Orders[user] = orders
	}
}

// Follow adds a house that somebody else is having drawn to the list of the
// user. It costs nothing.
func (service *Service) Follow(house houses.House, user string) error {
	id := house.ID()
	service.mutex.Lock()
	defer service.mutex.Unlock()
	_, classic := service.drawing[id]
	_, beta := service.drawing[id+betaSuffix]
	if !service.BetaEnabled() {
		beta = false
	}
	if (!classic && !beta) || user == "" ||
		slices.ContainsFunc(service.queue.Orders[user], func(order order) bool { return order.House == id }) {
		return nil
	}
	service.put(user, house)
	return service.saveQueue()
}

// Orders lists what the user has asked to draw, the newest first.
func (service *Service) Orders(user string) ([]Order, error) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	var orders []Order
	for _, one := range service.queue.Orders[user] {
		found := Order{House: one.House, At: one.At, Variant: one.Variant, City: one.City, FeatureID: one.FeatureID}
		if one.Variant == "approximate" {
			if !service.ApproximateEnabled() {
				continue
			}
			status, stage, err := service.orderStatus(one.House + approximateSuffix)
			if err != nil {
				return nil, err
			}
			found.Status, found.Stage = status, stage
			orders = append(orders, found)
			continue
		}
		status, stage, err := service.orderStatus(one.House)
		if err != nil {
			return nil, err
		}
		if service.BetaEnabled() {
			betaStatus, betaStage, err := service.orderStatus(one.House + betaSuffix)
			if err != nil {
				return nil, err
			}
			// One row per house, so beta-only pending work remains visible. A
			// finished variant suffices for ready, and one failure never hides it.
			if status != Drawing && betaStatus == Drawing || status != Drawing && status != Ready && betaStatus == Ready {
				status, stage = betaStatus, betaStage
			}
		}
		found.Status, found.Stage = status, stage
		orders = append(orders, found)
	}
	return orders, nil
}

func (service *Service) orderStatus(id string) (Status, Stage, error) {
	if stage, ok := service.drawing[id]; ok {
		return Drawing, stage, nil
	}
	if _, err := os.Stat(service.path(id, ".jpg")); err == nil {
		return Ready, "", nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return Failed, "", err
	}
	if service.pausedOrdinary[id] {
		return Drawing, Queued, nil
	}
	if known, err := service.recall(id); err != nil {
		return Failed, "", err
	} else if known != nil && known.Facts.Confidence == None {
		return Unknown, "", nil
	}
	return Failed, "", nil
}

// Resume goes on with the drawings that the last run of the server has not
// finished. They do not count again, and what was found out about a house is
// not paid for twice.
// pauseOrdinary retains an accepted, not-yet-started queued job as queued,
// and never changes its persisted tries or in-flight markers.
func (service *Service) pauseOrdinary(id string) {
	if service.pausedOrdinary == nil {
		service.pausedOrdinary = map[string]bool{}
	}
	service.pausedOrdinary[id] = true
}

func (service *Service) Resume(find func(id, city, feature string) (houses.House, bool)) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	for id, tries := range service.queue.Tries {
		delete(service.pausedOrdinary, id)
		if strings.HasSuffix(id, geometryCanarySuffix) {
			if _, active := service.drawing[id]; !active {
				service.abandonCanary(id)
			}
			continue
		}
		if strings.HasSuffix(id, approximateSuffix) {
			if _, running := service.drawing[id]; !running {
				service.resumeApproximate(id, tries)
			}
			continue
		}
		if strings.HasSuffix(id, betaSuffix) && !service.BetaEnabled() {
			continue
		}
		if _, ok := service.drawing[id]; ok {
			continue
		}
		houseID := strings.TrimSuffix(id, betaSuffix)
		city, feature := service.place(houseID)
		house, ok := find(houseID, city, feature)
		if _, err := os.Stat(service.path(id, ".jpg")); err == nil || !ok || tries >= maxTries {
			log.Printf("the drawing of %s is not resumed after %d attempts", id, tries)
			if err != nil {
				category := "retry_limit"
				if !ok {
					category = "house_unavailable"
				}
				if problemErr := service.recordProblems(id, []diagnostic{{stage: "queued", category: category}}, "failed"); problemErr != nil {
					log.Print("generation problems journal: could not write")
				}
			}
			delete(service.queue.Tries, id)
			delete(service.queue.InFlight, id)
			continue
		}
		if stage, started := service.queue.InFlight[id]; started {
			// Never replay paid work after a crash with an unknown outcome.
			service.failed[id] = service.now()
			if problemErr := service.recordProblems(id, []diagnostic{{stage: string(stage), category: "interrupted_unknown"}}, "failed"); problemErr != nil {
				log.Print("generation problems journal: could not write")
			}
			delete(service.queue.Tries, id)
			delete(service.queue.InFlight, id)
			continue
		}
		if citymap.OrdinaryPaidPaused(service.now()) {
			service.pauseOrdinary(id)
			continue
		}
		known, err := service.recall(id)
		if service.betaUnknownExpired(id, known) {
			known = nil
		}
		if err != nil {
			log.Printf("the drawing of %s starts again: %v", house.Address, err)
		}
		log.Printf("the drawing of %s goes on", house.Address)
		service.queue.Tries[id]++
		service.drawing[id] = Queued
		go service.run(id, house, known)
	}
	if err := service.saveQueue(); err != nil {
		log.Printf("queue of the drawings: %v", err)
	}
}

// done takes a finished drawing out of the queue.
func (service *Service) done(id string) {
	delete(service.queue.Tries, id)
	delete(service.queue.InFlight, id)
	delete(service.pausedOrdinary, id)
	if err := service.saveQueue(); err != nil {
		log.Printf("queue of the drawings: %v", err)
	}
}

// forget leaves only what is being drawn in the lists of the users.
func (service *Service) forget() error {
	for user, orders := range service.queue.Orders {
		orders = slices.DeleteFunc(orders, func(order order) bool {
			_, ok := service.drawing[order.House]
			_, beta := service.drawing[order.House+betaSuffix]
			_, approximate := service.drawing[order.House+approximateSuffix]
			return !ok && !beta && !approximate
		})
		if len(orders) == 0 {
			delete(service.queue.Orders, user)
		} else {
			service.queue.Orders[user] = orders
		}
	}
	return service.saveQueue()
}
