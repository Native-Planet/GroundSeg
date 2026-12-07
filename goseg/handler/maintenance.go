package handler

import (
	"errors"
	"fmt"
	"sync"
)

var shipMaintenance = struct {
	sync.Mutex
	active map[string]string
}{
	active: make(map[string]string),
}

type maintenanceBusy struct {
	ship, action string
}

func (e maintenanceBusy) Error() string {
	return fmt.Sprintf("%s already has %s maintenance running", e.ship, e.action)
}

func sameMaintenance(err error, action string) bool {
	var busy maintenanceBusy
	return errors.As(err, &busy) && busy.action == action
}

func beginShipMaintenance(patp, action string) (func(), error) {
	shipMaintenance.Lock()
	defer shipMaintenance.Unlock()
	if current, exists := shipMaintenance.active[patp]; exists {
		return nil, maintenanceBusy{patp, current}
	}
	shipMaintenance.active[patp] = action
	return func() {
		shipMaintenance.Lock()
		delete(shipMaintenance.active, patp)
		shipMaintenance.Unlock()
	}, nil
}
