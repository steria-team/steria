package pictures

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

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
	// Orders are what each user has asked to draw, the newest first.
	Orders map[string][]order `json:"orders"`
}

type order struct {
	House string    `json:"house"`
	At    time.Time `json:"at"`
}

// Order is a drawing that a user has asked for, with what became of it.
type Order struct {
	House string
	At    time.Time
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
	return write(service.queueFile(), data)
}

// put moves the house to the top of the list of the user.
func (service *Service) put(user, id string) {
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
	orders := slices.DeleteFunc(service.queue.Orders[user], func(order order) bool { return order.House == id })
	orders = slices.Insert(orders, 0, order{House: id, At: service.now().UTC()})
	service.queue.Orders[user] = orders[:min(len(orders), maxOrders)]
}

// Follow adds a house that somebody else is having drawn to the list of the
// user. It costs nothing.
func (service *Service) Follow(house houses.House, user string) error {
	id := house.ID()
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if _, ok := service.drawing[id]; !ok || user == "" ||
		slices.ContainsFunc(service.queue.Orders[user], func(order order) bool { return order.House == id }) {
		return nil
	}
	service.put(user, id)
	return service.saveQueue()
}

// Orders lists what the user has asked to draw, the newest first.
func (service *Service) Orders(user string) ([]Order, error) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	var orders []Order
	for _, one := range service.queue.Orders[user] {
		found := Order{House: one.House, At: one.At, Status: Failed}
		if stage, ok := service.drawing[one.House]; ok {
			found.Status, found.Stage = Drawing, stage
		} else if _, err := os.Stat(service.path(one.House, ".jpg")); err == nil {
			found.Status = Ready
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		} else if known, err := service.recall(one.House); err != nil {
			return nil, err
		} else if known != nil && known.Facts.Confidence == None {
			found.Status = Unknown
		}
		orders = append(orders, found)
	}
	return orders, nil
}

// Resume goes on with the drawings that the last run of the server has not
// finished. They do not count again, and what was found out about a house is
// not paid for twice.
func (service *Service) Resume(find func(id string) (houses.House, bool)) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	for id, tries := range service.queue.Tries {
		if _, ok := service.drawing[id]; ok {
			continue
		}
		house, ok := find(id)
		if _, err := os.Stat(service.path(id, ".jpg")); err == nil || !ok || tries >= maxTries {
			log.Printf("the drawing of %s is not resumed after %d attempts", id, tries)
			delete(service.queue.Tries, id)
			continue
		}
		known, err := service.recall(id)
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
	if err := service.saveQueue(); err != nil {
		log.Printf("queue of the drawings: %v", err)
	}
}

// forget leaves only what is being drawn in the lists of the users.
func (service *Service) forget() error {
	for user, orders := range service.queue.Orders {
		orders = slices.DeleteFunc(orders, func(order order) bool {
			_, ok := service.drawing[order.House]
			return !ok
		})
		if len(orders) == 0 {
			delete(service.queue.Orders, user)
		} else {
			service.queue.Orders[user] = orders
		}
	}
	return service.saveQueue()
}
