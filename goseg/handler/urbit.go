package handler

import (
	"encoding/json"
	"fmt"
	"groundseg/backups"
	"groundseg/broadcast"
	"groundseg/click"
	"groundseg/config"
	"groundseg/docker"
	"groundseg/exporter"
	"groundseg/startram"
	"groundseg/structs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"
)

// handle urbit-type events
func UrbitHandler(msg []byte) error {
	zap.L().Info("Urbit")
	var urbitPayload structs.WsUrbitPayload
	err := json.Unmarshal(msg, &urbitPayload)
	if err != nil {
		return fmt.Errorf("Couldn't unmarshal urbit payload: %v", err)
	}
	patp := urbitPayload.Payload.Patp
	shipConf := config.UrbitConf(patp)
	switch urbitPayload.Payload.Action {
	// show custom domain for urbit ship in UI
	case "toggle-alias":
		return toggleAlias(patp, shipConf)
		// exports
	case "export-bucket":
		return prepareExport(patp, true)
	case "export-ship":
		return prepareExport(patp, false)
	// set custom domains
	case "set-urbit-domain":
		return setUrbitDomain(patp, urbitPayload, shipConf)
	case "set-minio-domain":
		return setMinIODomain(patp, urbitPayload, shipConf)
	case "remove-minio-domain":
		return removeMinIODomain(patp, shipConf)
		// set whether or not ship wants startram reminders
	case "startram-reminder":
		return startramReminder(patp, urbitPayload.Payload.Remind, shipConf)
		// manual startram service deletion
	case "delete-service":
		return urbitDeleteStartramService(patp, urbitPayload.Payload.Service, shipConf)
		// urbit desks
	case "install-gallseg": // vere 3.0
		return installGallseg(patp, shipConf) // vere 3.0
	case "uninstall-gallseg": // vere 3.0
		return uninstallGallseg(patp, shipConf) // vere 3.0
	// ship operations
	case "chop": // vere 3.0
		return ChopPier(patp, shipConf) // vere 3.0
	case "roll-chop": // vere 3.0
		return rollChopPier(patp, shipConf) // vere 3.0
	case "pack":
		return packPier(patp, shipConf)
	case "pack-meld":
		return packMeldPier(patp, shipConf)
	case "rebuild-container":
		return rebuildContainer(patp, shipConf)
	case "toggle-minio-link":
		return toggleMinIOLink(patp, shipConf)
		// ship configuration
	case "pause-pack-schedule":
		return pausePackSchedule(patp, urbitPayload, shipConf)
	case "schedule-pack":
		return schedulePack(patp, urbitPayload, shipConf)
	case "loom":
		return handleLoom(patp, urbitPayload, shipConf)
	case "snaptime":
		return handleSnapTime(patp, urbitPayload, shipConf)
	case "extra-args":
		return handleExtraArgs(patp, urbitPayload, shipConf)
	case "vere-tag":
		return handleVereTag(patp, urbitPayload, shipConf)
	case "vere-bits":
		return handleVereBits(patp, urbitPayload, shipConf)
	case "toggle-boot-status":
		return toggleBootStatus(patp, shipConf)
	case "toggle-auto-reboot":
		return toggleAutoReboot(patp, shipConf)
	case "toggle-network":
		return toggleNetwork(patp, shipConf)
	case "toggle-devmode":
		return toggleDevMode(patp, shipConf)
	case "toggle-power":
		return togglePower(patp, shipConf)
	case "delete-ship":
		return deleteShip(patp, shipConf)
	case "toggle-chop-on-vere-update":
		return toggleChopOnVereUpdate(patp, shipConf)
	case "new-max-pier-size":
		return setNewMaxPierSize(patp, urbitPayload, shipConf)
	case "toggle-backup":
		return handleLocalToggleBackup(patp, shipConf)
	case "toggle-startram-backup":
		return handleStartramToggleBackup(patp, shipConf)
	case "local-backup":
		return handleLocalBackup(patp)
	case "schedule-local-backup":
		return handleScheduleLocalBackup(patp, urbitPayload, shipConf)
	case "restore-tlon-backup":
		return handleRestoreTlonBackup(patp, urbitPayload, shipConf)
	default:
		return fmt.Errorf("unrecognized urbit action: %v", urbitPayload.Payload.Action)
	}
}

// remove a string from a slice of strings
func cutSlice(slice []string, s string) []string {
	index := -1
	for i, v := range slice {
		if v == s {
			index = i
			break
		}
	}
	if index == -1 {
		return slice
	}
	return append(slice[:index], slice[index+1:]...)
}

// AreSubdomainsAliases checks if two subdomains are aliases of each other.
func AreSubdomainsAliases(domain1, domain2 string) (bool, error) {
	// Skip check for alt domains
	_, after, ok := strings.Cut(domain1, ".")
	if !ok {
		return false, fmt.Errorf("Invalid subdomain")
	}
	if config.StartramConfig.Cname != "" && after == config.StartramConfig.Cname {
		// if it matches startram alt cname, we good
		return true, nil
	}
	// Lookup CNAME for the first domain
	cname1, err := net.LookupCNAME(domain1)
	if err != nil {
		return false, err
	}

	// Lookup CNAME for the second domain
	cname2, err := net.LookupCNAME(domain2)
	if err != nil {
		return false, err
	}

	// Compare CNAMEs
	return cname1 == cname2, nil
}

func looksLikeObjectStoreAlias(patp string, alias string) bool {
	alias = strings.ToLower(strings.TrimSpace(alias))
	patp = strings.ToLower(strings.TrimSpace(patp))
	if alias == "" || patp == "" {
		return false
	}
	for _, prefix := range []string{
		"s3." + patp + ".",
		"bucket.s3." + patp + ".",
		"console.s3." + patp + ".",
	} {
		if strings.HasPrefix(alias, prefix) {
			return true
		}
	}
	return false
}

func WaitComplete(patp string) {
	_ = WaitCompleteWithTimeout(patp, 10*time.Minute)
}

func WaitCompleteWithTimeout(patp string, timeout time.Duration) error {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	timer := time.After(timeout)
	for {
		select {
		case <-ticker.C:
			statuses, err := docker.GetShipStatus([]string{patp})
			if err != nil {
				continue
			}
			status, exists := statuses[patp]
			if !exists {
				continue
			}
			if strings.Contains(status, "Up") {
				zap.L().Debug(fmt.Sprintf("%s continue waiting...", patp))
				continue
			}
			zap.L().Debug(fmt.Sprintf("%s finished", patp))
			return nil
		case <-timer:
			zap.L().Warn(fmt.Sprintf("%s timed out waiting for completion", patp))
			return fmt.Errorf("%s timed out waiting for completion", patp)
		}
	}
}

func updateDesiredContainerStatus(patp, desiredStatus string) {
	if containerState, exists := config.GetContainerState()[patp]; exists {
		containerState.DesiredStatus = desiredStatus
		config.UpdateContainerState(patp, containerState)
	}
}

func setShipBootStatus(patp, bootStatus string) error {
	return config.UpdateUrbitConfigForPier(patp, func(shipConf *structs.UrbitDocker) {
		shipConf.BootStatus = bootStatus
	})
}

func startShipWithDesiredStatus(patp, desiredStatus string) error {
	info, err := docker.StartContainer(patp, "vere")
	if err != nil {
		return err
	}
	if desiredStatus != "" {
		info.DesiredStatus = desiredStatus
	}
	config.UpdateContainerState(patp, info)
	return nil
}

func currentDesiredStatus(patp, status, bootStatus string) string {
	if containerState, exists := config.GetContainerState()[patp]; exists && containerState.DesiredStatus != "" {
		return containerState.DesiredStatus
	}
	if strings.Contains(status, "Up") || bootStatus == "boot" {
		return "running"
	}
	return "stopped"
}

func recordPackAttempt(patp string) error {
	now := time.Now().Unix()
	return config.UpdateUrbitConfigForPier(patp, func(shipConf *structs.UrbitDocker) {
		shipConf.MeldLast = strconv.FormatInt(now, 10)
	})
}

func restoreAfterMaintenanceError(patp, previousBootStatus, previousDesiredStatus string, shouldRestart bool) {
	if err := setShipBootStatus(patp, previousBootStatus); err != nil {
		zap.L().Warn(fmt.Sprintf("Failed to restore %s boot status to %s after maintenance error: %v", patp, previousBootStatus, err))
	}
	updateDesiredContainerStatus(patp, previousDesiredStatus)
	if !shouldRestart {
		return
	}
	statuses, err := docker.GetShipStatus([]string{patp})
	if err == nil && strings.Contains(statuses[patp], "Up") {
		return
	}
	if err := setShipBootStatus(patp, "boot"); err != nil {
		zap.L().Warn(fmt.Sprintf("Failed to set %s boot status during maintenance recovery: %v", patp, err))
		return
	}
	if err := startShipWithDesiredStatus(patp, "running"); err != nil {
		zap.L().Warn(fmt.Sprintf("Failed to restart %s after maintenance error: %v", patp, err))
	}
}

func urbitCleanDelete(patp string) error {
	getShipRunningStatus := func(patp string) (string, error) {
		statuses, err := docker.GetShipStatus([]string{patp})
		if err != nil {
			return "", fmt.Errorf("Failed to get statuses for %s: %v", patp, err)
		}
		status, exists := statuses[patp]
		if !exists {
			return "", fmt.Errorf("%s status doesn't exist", patp)
		}
		return status, nil
	}
	status, err := getShipRunningStatus(patp)
	if err == nil {
		isRunning := strings.Contains(status, "Up")
		if isRunning {
			if err := click.BarExit(patp); err != nil {
				zap.L().Error(fmt.Sprintf("Failed to stop %s with |exit: %v", patp, err))
			}
		}
		for {
			status, err := getShipRunningStatus(patp)
			if err != nil {
				break
			}
			zap.L().Debug(fmt.Sprintf("%s", status))
			if !strings.Contains(status, "Up") {
				break
			}
			time.Sleep(1 * time.Second)
		}
	}
	if err := docker.DeleteContainer(patp); err != nil {
		return fmt.Errorf("Failed to delete container %s", patp)
	}
	return nil
}

func installGallseg(patp string, shipConf structs.UrbitDocker) error {
	// run after complete
	defer func(patp string) {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "gallseg", Event: ""}
	}(patp)

	// initial transition
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "gallseg", Event: "loading"}

	// error handling
	handleError := func(patp, errMsg string, err error) error {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "gallseg", Event: "error"}
		time.Sleep(3 * time.Second)
		return fmt.Errorf("%s: %s: %v", patp, errMsg, err)
	}

	// if not-found, |install, if suspended, |revive
	status, err := click.GetDesk(patp, "groundseg", true)
	if err != nil {
		return handleError(patp, "Handler failed to get groundseg desk info", err)
	}
	if status == "not-found" {
		sourceShip := "~nattyv"
		err := click.InstallDesk(patp, sourceShip, "groundseg")
		if err != nil {
			return handleError(patp, "Handler failed to get install groundseg desk", err)
		}
	} else if status == "suspended" {
		err := click.ReviveDesk(patp, "groundseg")
		if err != nil {
			return handleError(patp, "Handler failed to revive groundseg desk", err)
		}
	}
	// wait for complete
	for {
		time.Sleep(5 * time.Second)
		status, err := click.GetDesk(patp, "groundseg", true)
		if err != nil {
			return handleError(patp, "Handler failed to get groundseg desk info after installation succeeded", err)
		}
		if status == "running" {
			docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "gallseg", Event: "success"}
			time.Sleep(3 * time.Second)
			break
		}
	}
	return nil
}

func uninstallGallseg(patp string, shipConf structs.UrbitDocker) error {
	// run after complete
	defer func(patp string) {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "gallseg", Event: ""}
	}(patp)

	// initial transition
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "gallseg", Event: "loading"}

	// error handling
	handleError := func(patp, errMsg string, err error) error {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "gallseg", Event: "error"}
		time.Sleep(3 * time.Second)
		return fmt.Errorf("%s: %s: %v", patp, errMsg, err)
	}

	// uninstall
	err := click.UninstallDesk(patp, "groundseg")
	if err != nil {
		return handleError(patp, "Handler failed to install uninstall the groundseg desk", err)
	}
	for {
		time.Sleep(5 * time.Second)
		status, err := click.GetDesk(patp, "groundseg", true)
		if err != nil {
			return handleError(patp, "Handler failed to get groundseg desk info after uninstallation succeeded", err)
		}
		if status != "running" {
			docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "gallseg", Event: "success"}
			time.Sleep(3 * time.Second)
			break
		}
	}
	return nil
}

func startramReminder(patp string, remind bool, shipConf structs.UrbitDocker) error {
	update := make(map[string]structs.UrbitDocker)
	shipConf.StartramReminder = remind
	update[patp] = shipConf
	if err := config.UpdateUrbitConfig(update); err != nil {
		return fmt.Errorf("Couldn't update urbit config: %v", err)
	}
	return nil
}

func urbitDeleteStartramService(patp string, service string, shipConf structs.UrbitDocker) error {
	conf := config.Conf()
	// check svc type, reconstruct subdomain

	// Accessing parts of the URL
	parts := strings.Split(conf.EndpointUrl, ".")
	if len(parts) < 2 {
		return fmt.Errorf("Failed to recreate subdomain for manual service deletion")
	} else {
		baseURL := parts[len(parts)-2] + "." + parts[len(parts)-1]
		var subdomain string
		switch service {
		case "urbit-web":
			subdomain = fmt.Sprintf("%s.%s", patp, baseURL)
		case "urbit-ames":
			subdomain = fmt.Sprintf("%s.%s.%s", "ames", patp, baseURL)
		case "minio":
			subdomain = fmt.Sprintf("%s.%s.%s", "s3", patp, baseURL)
		case "minio-console":
			subdomain = fmt.Sprintf("%s.%s.%s", "console.s3", patp, baseURL)
		case "minio-bucket":
			subdomain = fmt.Sprintf("%s.%s.%s", "bucket.s3", patp, baseURL)
		default:
			return fmt.Errorf("Invalid service type: unable to manually delete service")
		}
		if err := startram.SvcDelete(subdomain, service); err != nil {
			return fmt.Errorf("Failed to delete startram service: %v", err)
		} else {
			_, err := startram.Retrieve()
			if err != nil {
				return fmt.Errorf("Failed to retrieve after manual service deletion: %v", err)
			}
		}
		return nil
	}
}

func ScheduledPackPier(patp string, shipConf structs.UrbitDocker) error {
	err := packPierWithMode(patp, shipConf)
	if err != nil {
		if recordErr := recordPackAttempt(patp); recordErr != nil {
			zap.L().Warn(fmt.Sprintf("Failed to record scheduled pack attempt for %s after error %v: %v", patp, err, recordErr))
		}
	}
	return err
}

func packPier(patp string, shipConf structs.UrbitDocker) error {
	return packPierWithMode(patp, shipConf)
}

func packPierWithMode(patp string, shipConf structs.UrbitDocker) error {
	done, err := beginShipMaintenance(patp, "pack")
	if err != nil {
		return err
	}
	defer done()

	// error handling
	packError := func(err error) error {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "pack", Event: "error"}
		return err
	}
	// clear transition after end
	defer func() {
		time.Sleep(3 * time.Second)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "pack", Event: ""}
	}()
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "pack", Event: "packing"}
	statuses, err := docker.GetShipStatus([]string{patp})
	if err != nil {
		return packError(fmt.Errorf("Failed to get ship status for %s: %v", patp, err))
	}
	status, exists := statuses[patp]
	if !exists {
		return packError(fmt.Errorf("Failed to get ship status for %s: status doesn't exist!", patp))
	}
	previousBootStatus := shipConf.BootStatus
	previousDesiredStatus := currentDesiredStatus(patp, status, previousBootStatus)
	shouldRestart := previousDesiredStatus == "running" || previousBootStatus == "boot"

	// running
	if strings.Contains(status, "Up") {
		// send |pack
		if err := click.SendPack(patp); err != nil {
			return packError(fmt.Errorf("Failed to |pack to %s: %v", patp, err))
		}
		// not running
	} else {
		// set DesiredStatus to prevent auto-restart when pack container exits
		if containerState, exists := config.GetContainerState()[patp]; exists {
			containerState.DesiredStatus = "stopped"
			config.UpdateContainerState(patp, containerState)
		}
		// switch boot status to pack
		if err := setShipBootStatus(patp, "pack"); err != nil {
			return packError(fmt.Errorf("Failed to update %s urbit config to pack: %v", patp, err))
		}
		if err := startShipWithDesiredStatus(patp, "stopped"); err != nil {
			_ = setShipBootStatus(patp, previousBootStatus)
			updateDesiredContainerStatus(patp, previousDesiredStatus)
			return packError(fmt.Errorf("Failed to urth pack %s: %v", patp, err))
		}
		// wait for pack to complete before marking success
		if err := WaitCompleteWithTimeout(patp, 2*time.Hour); err != nil {
			return packError(err)
		}
		if shouldRestart {
			docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "pack", Event: "starting"}
			if err := setShipBootStatus(patp, "boot"); err != nil {
				return packError(fmt.Errorf("Failed to update %s urbit config to boot: %v", patp, err))
			}
			if err := startShipWithDesiredStatus(patp, "running"); err != nil {
				return packError(fmt.Errorf("Failed to restart %s after pack: %v", patp, err))
			}
		} else {
			if err := setShipBootStatus(patp, docker.PersistentBootStatusAfterContainerBuild(previousBootStatus)); err != nil {
				return packError(fmt.Errorf("Failed to restore %s boot status after pack: %v", patp, err))
			}
			updateDesiredContainerStatus(patp, "stopped")
		}
	}
	// set last meld
	if err := recordPackAttempt(patp); err != nil {
		return packError(fmt.Errorf("Failed to update %s urbit config with last meld time: %v", patp, err))
	}
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "pack", Event: "success"}
	return nil
}

func packMeldPier(patp string, shipConf structs.UrbitDocker) error {
	done, err := beginShipMaintenance(patp, "pack-meld")
	if err != nil {
		return err
	}
	defer done()

	var (
		previousBootStatus    = shipConf.BootStatus
		previousDesiredStatus string
		shouldRestart         bool
		maintenanceChanged    bool
	)
	packMeldError := func(err error) error {
		if maintenanceChanged {
			restoreAfterMaintenanceError(patp, previousBootStatus, previousDesiredStatus, shouldRestart)
		}
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "packMeld", Event: "error"}
		return err
	}
	// clear transition after end
	defer func() {
		time.Sleep(3 * time.Second)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "packMeld", Event: ""}
	}()
	statuses, err := docker.GetShipStatus([]string{patp})
	if err != nil {
		return packMeldError(fmt.Errorf("Failed to get ship status for %s: %v", patp, err))
	}
	status, exists := statuses[patp]
	if !exists {
		return packMeldError(fmt.Errorf("Failed to get ship status for %s: status doesn't exist!", patp))
	}
	isRunning := strings.Contains(status, "Up")
	previousDesiredStatus = currentDesiredStatus(patp, status, previousBootStatus)
	shouldRestart = isRunning || previousDesiredStatus == "running" || previousBootStatus == "boot"
	// set DesiredStatus to prevent auto-restart from die/stop event handlers during maintenance
	if containerState, exists := config.GetContainerState()[patp]; exists {
		containerState.DesiredStatus = "stopped"
		config.UpdateContainerState(patp, containerState)
	}
	maintenanceChanged = true
	if isRunning {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "packMeld", Event: "stopping"}
		if err := click.BarExit(patp); err != nil {
			zap.L().Error(fmt.Sprintf("Failed to stop ship with |exit for pack & meld %s: %v", patp, err))
			if err = docker.StopContainerByName(patp); err != nil {
				zap.L().Error(fmt.Sprintf("Failed to stop ship for pack & meld %s: %v", patp, err))
			}
		}
		if err := WaitCompleteWithTimeout(patp, 10*time.Minute); err != nil {
			return packMeldError(err)
		}
	}
	// stop ship
	// start ship as pack
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "packMeld", Event: "packing"}
	zap.L().Info(fmt.Sprintf("Attempting to urth pack %s", patp))
	if err := setShipBootStatus(patp, "pack"); err != nil {
		return packMeldError(fmt.Errorf("Failed to update %s urbit config to pack: %v", patp, err))
	}
	if err := startShipWithDesiredStatus(patp, "stopped"); err != nil {
		return packMeldError(fmt.Errorf("Failed to urth pack %s: %v", patp, err))
	}

	zap.L().Info(fmt.Sprintf("Waiting for urth pack to complete for %s", patp))
	if err := WaitCompleteWithTimeout(patp, 2*time.Hour); err != nil {
		return packMeldError(err)
	}

	// start ship as meld
	zap.L().Info(fmt.Sprintf("Attempting to urth meld %s", patp))
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "packMeld", Event: "melding"}
	if err := setShipBootStatus(patp, "meld"); err != nil {
		return packMeldError(fmt.Errorf("Failed to update %s urbit config to meld: %v", patp, err))
	}
	if err := startShipWithDesiredStatus(patp, "stopped"); err != nil {
		return packMeldError(fmt.Errorf("Failed to urth meld %s: %v", patp, err))
	}

	zap.L().Info(fmt.Sprintf("Waiting for urth meld to complete for %s", patp))
	if err := WaitCompleteWithTimeout(patp, 2*time.Hour); err != nil {
		return packMeldError(err)
	}

	// start ship if "boot"
	if shouldRestart {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "packMeld", Event: "starting"}
		// restore DesiredStatus so normal auto-restart behavior resumes
		if containerState, exists := config.GetContainerState()[patp]; exists {
			containerState.DesiredStatus = "running"
			config.UpdateContainerState(patp, containerState)
		}
		if err := setShipBootStatus(patp, "boot"); err != nil {
			return packMeldError(fmt.Errorf("Failed to update %s urbit config to boot: %v", patp, err))
		}
		if err := startShipWithDesiredStatus(patp, "running"); err != nil {
			return packMeldError(fmt.Errorf("Failed to restart %s after pack & meld: %v", patp, err))
		}
	} else {
		if err := setShipBootStatus(patp, docker.PersistentBootStatusAfterContainerBuild(previousBootStatus)); err != nil {
			return packMeldError(fmt.Errorf("Failed to restore %s boot status after pack & meld: %v", patp, err))
		}
		updateDesiredContainerStatus(patp, "stopped")
	}
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "packMeld", Event: "success"}
	return nil
}

func toggleAlias(patp string, shipConf structs.UrbitDocker) error {
	if shipConf.ShowUrbitWeb == "custom" {
		shipConf.ShowUrbitWeb = "default"
	} else {
		shipConf.ShowUrbitWeb = "custom"
	}
	update := make(map[string]structs.UrbitDocker)
	update[patp] = shipConf
	if err := config.UpdateUrbitConfig(update); err != nil {
		return fmt.Errorf("Couldn't update urbit config: %v", err)
	}
	return nil
}

func setUrbitDomain(patp string, urbitPayload structs.WsUrbitPayload, shipConf structs.UrbitDocker) error {
	alias := strings.TrimSpace(urbitPayload.Payload.Domain)
	if looksLikeObjectStoreAlias(patp, alias) {
		zap.L().Warn(fmt.Sprintf("Rerouting S3-style alias submitted via Urbit domain action for %s: %s", patp, alias))
		urbitPayload.Payload.Domain = alias
		return setMinIODomain(patp, urbitPayload, shipConf)
	}
	defer func() {
		time.Sleep(1 * time.Second)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "urbitDomain", Event: ""}
	}()
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "urbitDomain", Event: "loading"}
	// check if new domain is valid
	oldDomain := shipConf.WgURL
	areAliases, err := AreSubdomainsAliases(alias, oldDomain)
	if err != nil {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "urbitDomain", Event: "error"}
		return fmt.Errorf("Failed to check Urbit domain alias for %s: %v", patp, err)
	}
	if !areAliases {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "urbitDomain", Event: "error"}
		return fmt.Errorf("Invalid Urbit domain alias for %s", patp)
	}
	// Creae Alias
	if err := startram.AliasCreate(patp, alias); err != nil {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "urbitDomain", Event: "error"}
		return err
	}
	shipConf.CustomUrbitWeb = alias
	shipConf.ShowUrbitWeb = "custom" // or "default"
	update := make(map[string]structs.UrbitDocker)
	update[patp] = shipConf
	if err := config.UpdateUrbitConfig(update); err != nil {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "urbitDomain", Event: "error"}
		return fmt.Errorf("Couldn't update urbit config: %v", err)
	}
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "urbitDomain", Event: "success"}
	time.Sleep(3 * time.Second)
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "urbitDomain", Event: "done"}
	return nil
}

func setMinIODomain(patp string, urbitPayload structs.WsUrbitPayload, shipConf structs.UrbitDocker) error {
	defer func() {
		time.Sleep(1 * time.Second)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "minioDomain", Event: ""}
	}()
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "minioDomain", Event: "loading"}

	alias := strings.TrimSpace(urbitPayload.Payload.Domain)
	if alias == "" {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "minioDomain", Event: "error"}
		return fmt.Errorf("RustFS domain cannot be empty for %s", patp)
	}

	conf := config.Conf()
	oldShipConf := shipConf
	remoteObjectStore := docker.ObjectStoreUsesRemoteDomain(conf, shipConf)
	if remoteObjectStore {
		oldDomain := fmt.Sprintf("s3.%s", shipConf.WgURL)
		areAliases, err := AreSubdomainsAliases(alias, oldDomain)
		if err != nil {
			docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "minioDomain", Event: "error"}
			return fmt.Errorf("Failed to check RustFS domain alias for %s: %v", patp, err)
		}
		if !areAliases {
			docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "minioDomain", Event: "error"}
			return fmt.Errorf("Invalid RustFS domain alias for %s", patp)
		}
		if err := startram.AliasCreate(fmt.Sprintf("s3.%s", patp), alias); err != nil {
			docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "minioDomain", Event: "error"}
			return err
		}
	}

	docker.SetObjectStoreCustomDomain(conf, &shipConf, alias)
	update := make(map[string]structs.UrbitDocker)
	update[patp] = shipConf
	if err := config.UpdateUrbitConfig(update); err != nil {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "minioDomain", Event: "error"}
		return fmt.Errorf("Couldn't update urbit config: %v", err)
	}
	if err := recreateObjectStoreContainer(patp); err != nil {
		rollback := map[string]structs.UrbitDocker{patp: oldShipConf}
		if rollbackErr := config.UpdateUrbitConfig(rollback); rollbackErr != nil {
			zap.L().Error(fmt.Sprintf("Couldn't roll back RustFS domain change for %s after recreate failure: %v", patp, rollbackErr))
		} else if rollbackStartErr := recreateObjectStoreContainer(patp); rollbackStartErr != nil {
			zap.L().Error(fmt.Sprintf("Couldn't restore RustFS container for %s after recreate failure: %v", patp, rollbackStartErr))
		}
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "minioDomain", Event: "error"}
		return err
	}
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "minioDomain", Event: "success"}
	time.Sleep(3 * time.Second)
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "minioDomain", Event: "done"}
	return nil
}

func removeMinIODomain(patp string, shipConf structs.UrbitDocker) error {
	defer func() {
		time.Sleep(1 * time.Second)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "minioDomain", Event: ""}
	}()
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "minioDomain", Event: "loading"}

	conf := config.Conf()
	oldShipConf := shipConf
	alias := strings.TrimSpace(docker.ObjectStoreCustomDomain(conf, shipConf))
	if alias == "" {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "minioDomain", Event: "error"}
		return fmt.Errorf("RustFS custom domain is not configured for %s", patp)
	}

	if docker.ObjectStoreUsesRemoteDomain(conf, shipConf) {
		if err := startram.AliasDelete(fmt.Sprintf("s3.%s", patp), alias); err != nil {
			docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "minioDomain", Event: "error"}
			return err
		}
	}

	docker.ClearObjectStoreCustomDomain(conf, &shipConf)
	update := map[string]structs.UrbitDocker{patp: shipConf}
	if err := config.UpdateUrbitConfig(update); err != nil {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "minioDomain", Event: "error"}
		return fmt.Errorf("Couldn't update urbit config: %v", err)
	}
	if err := recreateObjectStoreContainer(patp); err != nil {
		rollback := map[string]structs.UrbitDocker{patp: oldShipConf}
		if rollbackErr := config.UpdateUrbitConfig(rollback); rollbackErr != nil {
			zap.L().Error(fmt.Sprintf("Couldn't roll back RustFS domain removal for %s after recreate failure: %v", patp, rollbackErr))
		} else if rollbackStartErr := recreateObjectStoreContainer(patp); rollbackStartErr != nil {
			zap.L().Error(fmt.Sprintf("Couldn't restore RustFS container for %s after recreate failure: %v", patp, rollbackStartErr))
		}
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "minioDomain", Event: "error"}
		return err
	}
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "minioDomain", Event: "success"}
	time.Sleep(3 * time.Second)
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "minioDomain", Event: "done"}
	return nil
}

func ChopPier(patp string, shipConf structs.UrbitDocker) error {
	return performChop(patp, shipConf, "chop", false, false)
}

func ScheduledChopPier(patp string, shipConf structs.UrbitDocker) error {
	return performChop(patp, shipConf, "chop", true, true)
}

func toggleChopOnVereUpdate(patp string, shipConf structs.UrbitDocker) error {
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "chopOnUpgrade", Event: "loading"}
	defer func() {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "chopOnUpgrade", Event: ""}
	}()
	update := make(map[string]structs.UrbitDocker)
	if shipConf.ChopOnUpgrade == false {
		shipConf.ChopOnUpgrade = true
	} else {
		shipConf.ChopOnUpgrade = false
	}
	update[patp] = shipConf
	if err := config.UpdateUrbitConfig(update); err != nil {
		return fmt.Errorf("Couldn't update urbit config: %v", err)
	}
	return nil
}

func deleteShip(patp string, shipConf structs.UrbitDocker) error {
	conf := config.Conf()
	disableHermesIfAssignedTo(patp)
	// update DesiredStatus to 'stopped'
	contConf := config.GetContainerState()
	patpConf := contConf[patp]
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "deleteShip", Event: "stopping"}
	patpConf.DesiredStatus = "stopped"
	contConf[patp] = patpConf
	config.UpdateContainerState(patp, patpConf)
	if err := click.BarExit(patp); err != nil {
		zap.L().Error(fmt.Sprintf("%v", err))
		if err := docker.StopContainerByName(patp); err != nil {
			return fmt.Errorf("Couldn't stop docker container for %v: %v", patp, err)
		}
	}
	if err := docker.DeleteContainer(patp); err != nil {
		return fmt.Errorf("Couldn't delete docker container for %v: %v", patp, err)
	}
	if conf.WgRegistered {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "deleteShip", Event: "removing-services"}
		if err := startram.SvcDelete(patp, "urbit"); err != nil {
			zap.L().Error(fmt.Sprintf("Couldn't remove urbit anchor for %v: %v", patp, err))
		}
		if err := startram.SvcDelete("s3."+patp, "s3"); err != nil {
			zap.L().Error(fmt.Sprintf("Couldn't remove s3 anchor for %v: %v", patp, err))
		}
		if err := docker.DeleteContainer(docker.GetObjectStoreContainerName(patp)); err != nil {
			zap.L().Error(fmt.Sprintf("Couldn't delete object store container for %v: %v", patp, err))
		}
	}
	// get custom directory info before deleting config
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "deleteShip", Event: "deleting"}
	if err := config.RemoveUrbitConfig(patp); err != nil {
		zap.L().Error(fmt.Sprintf("Couldn't remove config for %v: %v", patp, err))
	}
	conf = config.Conf()
	piers := cutSlice(conf.Piers, patp)
	if err := config.UpdateConf(map[string]any{
		"piers": piers,
	}); err != nil {
		zap.L().Error(fmt.Sprintf("Error updating config: %v", err))
	}
	customLoc, ok := shipConf.CustomPierLocation.(string) // Type assertion to string
	if ok {
		if _, err := os.Stat(customLoc); !os.IsNotExist(err) {
			if err := os.RemoveAll(customLoc); err != nil {
				return fmt.Errorf("couldn't remove directory at %s: %v", customLoc, err)
			}
		}
	} else {
		if err := docker.DeleteVolume(patp); err != nil {
			return fmt.Errorf("Couldn't remove docker volume for %v: %v", patp, err)
		}
	}
	config.DeleteContainerState(patp)
	zap.L().Info(fmt.Sprintf("%v container deleted", patp))
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "deleteShip", Event: "success"}
	time.Sleep(3 * time.Second)
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "deleteShip", Event: "done"}

	time.Sleep(1 * time.Second)
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "deleteShip", Event: ""}
	// remove from broadcast
	if err := broadcast.ReloadUrbits(); err != nil {
		zap.L().Error(fmt.Sprintf("Error updating broadcast: %v", err))
	}
	return nil
}

func prepareExport(patp string, bucket bool) error {
	container, transition, compressed := patp, "exportShip", "shipCompressed"
	if bucket {
		container, transition, compressed = docker.GetObjectStoreContainerName(patp), "exportBucket", "bucketCompressed"
	}
	state := func(event string) {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: transition, Event: event}
	}
	if !configuredPier(patp) {
		return fmt.Errorf("unknown ship %q", patp)
	}
	done, err := beginShipMaintenance(container, "export")
	if err != nil {
		if !sameMaintenance(err, "export") {
			state("error: " + err.Error())
		}
		return err
	}
	if exporter.ReportReady(container, state) {
		done()
		return nil
	}
	go func() {
		defer done()
		report := func(percent int) {
			docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: compressed, Value: percent}
		}
		if err := buildExport(patp, container, state, report); err != nil {
			zap.L().Error(fmt.Sprintf("Export of %s failed: %v", container, err))
			state("error: " + err.Error())
			return
		}
		state("ready")
	}()
	return nil
}

func buildExport(patp, container string, state func(string), report func(int)) (exportErr error) {
	if container == patp {
		ship, err := docker.FindContainer(patp)
		if err != nil {
			return err
		}
		conf := config.UrbitConf(patp)
		running := ship.State == "running"
		desired := currentDesiredStatus(patp, ship.Status, conf.BootStatus)
		if err := setShipBootStatus(patp, "noboot"); err != nil {
			return err
		}
		updateDesiredContainerStatus(patp, "stopped")
		// The ship stays offline for transfer once the archive is complete.
		defer func() {
			if exportErr != nil {
				restoreAfterMaintenanceError(patp, conf.BootStatus, desired, running)
			}
		}()
		state("stopping")
		if running {
			if err := click.BarExit(patp); err != nil {
				if err := docker.StopContainerByName(patp); err != nil {
					return err
				}
			}
		}
		if _, err := docker.WaitForExit(ship.ID, 10*time.Minute); err != nil {
			return err
		}
	}
	report(0)
	state("compressing")
	return exporter.Prepare(container, report, func() { state("") })
}

func togglePower(patp string, shipConf structs.UrbitDocker) error {
	done, err := beginShipMaintenance(patp, "power")
	if err != nil {
		return err
	}
	defer done()
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "togglePower", Event: "loading"}
	defer func() {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "togglePower", Event: ""}
	}()
	if err := config.LoadUrbitConfig(patp); err != nil {
		return fmt.Errorf("Failed to load fresh urbit config for %s: %v", patp, err)
	}
	shipConf = config.UrbitConf(patp)
	statuses, err := docker.GetShipStatus([]string{patp})
	if err != nil {
		return fmt.Errorf("Failed to get ship status for %s: %v", patp, err)
	}
	status, exists := statuses[patp]
	if !exists {
		return fmt.Errorf("Failed to get ship status for %s: status doesn't exist!", patp)
	}
	isRunning := strings.Contains(status, "Up")
	transition, err := docker.PlanPowerTransition(shipConf.BootStatus, isRunning)
	if err != nil {
		return fmt.Errorf("Couldn't toggle power for %s: %v", patp, err)
	}
	if transition.UpdateBootStatus {
		if docker.IsMaintenanceBootStatus(shipConf.BootStatus) && !isRunning {
			zap.L().Warn(fmt.Sprintf("Recovering stale maintenance boot status %s for %s", shipConf.BootStatus, patp))
		}
		shipConf.BootStatus = transition.BootStatus
		update := make(map[string]structs.UrbitDocker)
		update[patp] = shipConf
		if err := config.UpdateUrbitConfig(update); err != nil {
			return fmt.Errorf("Couldn't update urbit config: %v", err)
		}
	}
	if transition.DesiredStatus != "" {
		updateDesiredContainerStatus(patp, transition.DesiredStatus)
	}
	if transition.Stop {
		err := click.BarExit(patp)
		if err != nil {
			zap.L().Error(fmt.Sprintf("%v", err))
			if err := docker.StopContainerByName(patp); err != nil {
				zap.L().Error(fmt.Sprintf("%v", err))
			}
		}
	}
	if transition.Start {
		info, err := docker.StartContainer(patp, "vere")
		if err != nil {
			return fmt.Errorf("Failed to start %s: %v", patp, err)
		}
		config.UpdateContainerState(patp, info)
	}
	return nil
}

func toggleDevMode(patp string, shipConf structs.UrbitDocker) error {
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "toggleDevMode", Event: "loading"}
	defer func() { docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "toggleDevMode", Event: ""} }()
	if shipConf.DevMode == true {
		shipConf.DevMode = false
	} else {
		shipConf.DevMode = true
	}
	update := make(map[string]structs.UrbitDocker)
	update[patp] = shipConf
	if err := config.UpdateUrbitConfig(update); err != nil {
		return fmt.Errorf("Couldn't update urbit config: %v", err)
	}
	if err := urbitCleanDelete(patp); err != nil {
		zap.L().Error(fmt.Sprintf("Container deletion for rebuild-container failed: %v", err))
	}
	_, err := docker.StartContainer(patp, "vere")
	if err != nil {
		zap.L().Error(fmt.Sprintf("%v", err))
	}
	return nil
}

func rebuildContainer(patp string, shipConf structs.UrbitDocker) error {
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "rebuildContainer", Event: "loading"}
	if err := urbitCleanDelete(patp); err != nil {
		zap.L().Error(fmt.Sprintf("Container deletion for rebuild-container failed: %v", err))
	}
	if shipConf.BootStatus != "noboot" {
		_, err := docker.StartContainer(patp, "vere")
		if err != nil {
			docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "rebuildContainer", Event: "error"}
			time.Sleep(3 * time.Second)
			docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "rebuildContainer", Event: ""}
			return fmt.Errorf("Failed to start for rebuild container %s: %v", patp, err)
		}
	} else {
		_, err := docker.CreateContainer(patp, "vere")
		if err != nil {
			docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "rebuildContainer", Event: "error"}
			time.Sleep(3 * time.Second)
			docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "rebuildContainer", Event: ""}
			return fmt.Errorf("Failed to create for rebuild container %s: %v", patp, err)
		}
	}
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "rebuildContainer", Event: "success"}
	time.Sleep(3 * time.Second)
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "rebuildContainer", Event: ""}
	return nil
}

func toggleNetwork(patp string, shipConf structs.UrbitDocker) error {
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "toggleNetwork", Event: "loading"}
	defer func() { docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "toggleNetwork", Event: ""} }()
	currentNetwork := shipConf.Network
	conf := config.Conf()
	zap.L().Warn(fmt.Sprintf("%v", currentNetwork))
	if currentNetwork == "wireguard" {
		shipConf.Network = "bridge"
		update := make(map[string]structs.UrbitDocker)
		update[patp] = shipConf
		if err := config.UpdateUrbitConfig(update); err != nil {
			return fmt.Errorf("Couldn't update urbit config: %v", err)
		}
		if err := urbitCleanDelete(patp); err != nil {
			zap.L().Error(fmt.Sprintf("Container deletion for rebuild-container failed: %v", err))
		}
	} else if currentNetwork != "wireguard" && conf.WgRegistered == true {
		shipConf.Network = "wireguard"
		update := make(map[string]structs.UrbitDocker)
		update[patp] = shipConf
		if err := config.UpdateUrbitConfig(update); err != nil {
			return fmt.Errorf("Couldn't update urbit config: %v", err)
		}
		if err := urbitCleanDelete(patp); err != nil {
			zap.L().Error(fmt.Sprintf("Container deletion for rebuild-container failed: %v", err))
		}
	} else {
		return fmt.Errorf("No remote registration")
	}
	if shipConf.BootStatus == "boot" {
		if _, err := docker.StartContainer(patp, "vere"); err != nil {
			zap.L().Error(fmt.Sprintf("Couldn't start %v: %v", patp, err))
		}
	}
	if err := recreateObjectStoreContainer(patp); err != nil {
		return err
	}
	restartHermesForShipIfEnabled(patp)
	return nil
}

func recreateObjectStoreContainer(patp string) error {
	if !config.Conf().WgRegistered {
		return nil
	}
	containerName := docker.GetObjectStoreContainerName(patp)
	info, err := docker.StartContainer(containerName, "minio")
	if err != nil {
		return fmt.Errorf("Couldn't recreate RustFS container for %s: %v", patp, err)
	}
	config.UpdateContainerState(containerName, info)
	return nil
}

func toggleBootStatus(patp string, shipConf structs.UrbitDocker) error {
	if shipConf.BootStatus == "ignore" {
		statusMap, err := docker.GetShipStatus([]string{patp})
		if err != nil {
			zap.L().Error(fmt.Sprintf("Failed to get ship status for %s", patp))
		}
		status, exists := statusMap[patp]
		if !exists {
			zap.L().Error(fmt.Sprintf("Running status for %s doesn't exist", patp))
		}
		if strings.Contains(status, "Up") {
			shipConf.BootStatus = "boot"
		} else {
			shipConf.BootStatus = "noboot"
		}
	} else {
		shipConf.BootStatus = "ignore"
	}
	update := make(map[string]structs.UrbitDocker)
	update[patp] = shipConf
	if err := config.UpdateUrbitConfig(update); err != nil {
		return fmt.Errorf("Couldn't update urbit config: %v", err)
	}
	return nil
}

func toggleAutoReboot(patp string, shipConf structs.UrbitDocker) error {
	if err := config.LoadUrbitConfig(patp); err != nil {
		return fmt.Errorf("Failed to load fresh urbit config: %v", err)
	}
	if boolValue, ok := shipConf.DisableShipRestarts.(bool); ok {
		shipConf.DisableShipRestarts = !boolValue
	} else {
		shipConf.DisableShipRestarts = true
	}
	update := make(map[string]structs.UrbitDocker)
	update[patp] = shipConf
	if err := config.UpdateUrbitConfig(update); err != nil {
		return fmt.Errorf("Couldn't update urbit config: %v", err)
	}
	broadcast.BroadcastToClients()
	return nil
}

func toggleMinIOLink(patp string, shipConf structs.UrbitDocker) error {
	// todo: scry for actual info
	isLinked := shipConf.MinIOLinked
	if isLinked {
		// unlink from urbit
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "toggleMinIOLink", Event: "unlinking"}
		if err := click.UnlinkStorage(patp); err != nil {
			return fmt.Errorf("Failed to unlink RustFS information %s: %v", patp, err)
		}

		// Update config
		update := make(map[string]structs.UrbitDocker)
		shipConf.MinIOLinked = false
		update[patp] = shipConf
		if err := config.UpdateUrbitConfig(update); err != nil {
			return fmt.Errorf("Couldn't update urbit config: %v", err)
		}

		// Success
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "toggleMinIOLink", Event: "unlink-success"}
		time.Sleep(1 * time.Second)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "toggleMinIOLink", Event: ""}
	} else {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "toggleMinIOLink", Event: "linking"}
		// create service account
		svcAccount, err := docker.CreateObjectStoreCredentials(patp)
		if err != nil {
			return fmt.Errorf("Failed to create RustFS credentials for %s: %v", patp, err)
		}
		endpoint, err := docker.GetObjectStoreLinkEndpoint(patp)
		if err != nil {
			return fmt.Errorf("Failed to determine RustFS endpoint for %s: %v", patp, err)
		}
		// link to urbit
		if err := click.LinkStorage(patp, endpoint, svcAccount); err != nil {
			return fmt.Errorf("Failed to link RustFS information %s: %v", patp, err)
		}

		// Update config
		update := make(map[string]structs.UrbitDocker)
		shipConf.MinIOLinked = true
		update[patp] = shipConf
		if err := config.UpdateUrbitConfig(update); err != nil {
			return fmt.Errorf("Couldn't update urbit config: %v", err)
		}
		if err := docker.MarkObjectStoreLinkConfigured(patp); err != nil {
			zap.L().Warn(fmt.Sprintf("Couldn't persist S3 link marker for %s: %v", patp, err))
		}

		// Success
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "toggleMinIOLink", Event: "success"}
		time.Sleep(1 * time.Second)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "toggleMinIOLink", Event: ""}
	}
	return nil
}

func handleLoom(patp string, urbitPayload structs.WsUrbitPayload, shipConf structs.UrbitDocker) error {
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "loom", Event: "loading"}
	shipConf.LoomSize = urbitPayload.Payload.Value
	update := make(map[string]structs.UrbitDocker)
	update[patp] = shipConf
	if err := config.UpdateUrbitConfig(update); err != nil {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "loom", Event: "error"}
		time.Sleep(3 * time.Second)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "loom", Event: "done"}
		time.Sleep(1 * time.Second)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "loom", Event: ""}
		return fmt.Errorf("Couldn't update urbit config: %v", err)
	}
	if err := urbitCleanDelete(patp); err != nil {
		zap.L().Error(fmt.Sprintf("Container deletion for rebuild-container failed: %v", err))
	}
	if shipConf.BootStatus == "boot" {
		if _, err := docker.StartContainer(patp, "vere"); err != nil {
			zap.L().Error(fmt.Sprintf("Couldn't start %v: %v", patp, err))
		}
	}
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "loom", Event: "success"}
	time.Sleep(3 * time.Second)
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "loom", Event: "done"}
	time.Sleep(1 * time.Second)
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "loom", Event: ""}
	return nil
}

func handleSnapTime(patp string, urbitPayload structs.WsUrbitPayload, shipConf structs.UrbitDocker) error {
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "snapTime", Event: "loading"}
	shipConf.SnapTime = urbitPayload.Payload.Value
	update := make(map[string]structs.UrbitDocker)
	update[patp] = shipConf
	if err := config.UpdateUrbitConfig(update); err != nil {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "snapTime", Event: "error"}
		time.Sleep(3 * time.Second)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "snapTime", Event: "done"}
		time.Sleep(1 * time.Second)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "snapTime", Event: ""}
		return fmt.Errorf("Couldn't update urbit config: %v", err)
	}
	if err := urbitCleanDelete(patp); err != nil {
		zap.L().Error(fmt.Sprintf("Container deletion for rebuild-container failed: %v", err))
	}
	if shipConf.BootStatus == "boot" {
		if _, err := docker.StartContainer(patp, "vere"); err != nil {
			zap.L().Error(fmt.Sprintf("Couldn't start %v: %v", patp, err))
		}
	}
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "snapTime", Event: "success"}
	time.Sleep(3 * time.Second)
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "snapTime", Event: "done"}
	time.Sleep(1 * time.Second)
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "snapTime", Event: ""}
	return nil
}

func handleExtraArgs(patp string, urbitPayload structs.WsUrbitPayload, shipConf structs.UrbitDocker) error {
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "extraArgs", Event: "loading"}
	fail := func(message string, err error) error {
		text := fmt.Sprintf("%s: %v", message, err)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "extraArgs", Event: text}
		time.Sleep(3 * time.Second)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "extraArgs", Event: ""}
		return err
	}

	extraArgs := strings.TrimSpace(urbitPayload.Payload.ExtraArgs)
	if _, err := docker.ValidatePersistentExtraArgs(extraArgs); err != nil {
		return fail("Invalid CLI flags", err)
	}

	shipConf.ExtraArgs = extraArgs
	update := make(map[string]structs.UrbitDocker)
	update[patp] = shipConf
	if err := config.UpdateUrbitConfig(update); err != nil {
		return fail("Couldn't update urbit config", err)
	}
	if err := urbitCleanDelete(patp); err != nil {
		zap.L().Error(fmt.Sprintf("Container deletion for extra args rebuild failed: %v", err))
	}

	if shipConf.BootStatus != "noboot" {
		if _, err := docker.StartContainer(patp, "vere"); err != nil {
			return fail(fmt.Sprintf("Couldn't start %s", patp), err)
		}
	} else {
		if _, err := docker.CreateContainer(patp, "vere"); err != nil {
			return fail(fmt.Sprintf("Couldn't create %s", patp), err)
		}
	}

	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "extraArgs", Event: "success"}
	time.Sleep(3 * time.Second)
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "extraArgs", Event: ""}
	return nil
}

func handleVereTag(patp string, urbitPayload structs.WsUrbitPayload, shipConf structs.UrbitDocker) error {
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "vereTag", Event: "loading"}
	fail := func(message string, err error) error {
		text := fmt.Sprintf("%s: %v", message, err)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "vereTag", Event: text}
		time.Sleep(3 * time.Second)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "vereTag", Event: ""}
		return err
	}

	tag := strings.TrimSpace(urbitPayload.Payload.VereTag)
	if tag != "" {
		tags, err := docker.GetVereImageTags()
		if err != nil {
			return fail("Couldn't fetch Vere image tags", err)
		}
		if !slices.Contains(tags, tag) {
			return fail("Invalid Vere image tag", fmt.Errorf("%q is not present on Docker Hub", tag))
		}
	}

	shipConf.UrbitImageTagOverride = tag
	update := make(map[string]structs.UrbitDocker)
	update[patp] = shipConf
	if err := config.UpdateUrbitConfig(update); err != nil {
		return fail("Couldn't update urbit config", err)
	}
	if err := urbitCleanDelete(patp); err != nil {
		zap.L().Error(fmt.Sprintf("Container deletion for Vere tag rebuild failed: %v", err))
	}

	if shipConf.BootStatus != "noboot" {
		if _, err := docker.StartContainer(patp, "vere"); err != nil {
			return fail(fmt.Sprintf("Couldn't start %s", patp), err)
		}
	} else {
		if _, err := docker.CreateContainer(patp, "vere"); err != nil {
			return fail(fmt.Sprintf("Couldn't create %s", patp), err)
		}
	}
	restartHermesForShipIfEnabled(patp)
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "vereTag", Event: "success"}
	time.Sleep(3 * time.Second)
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "vereTag", Event: ""}
	return nil
}

// switch a ship between the 32-bit and 64-bit vere binaries shipped in the urbit image
func handleVereBits(patp string, urbitPayload structs.WsUrbitPayload, shipConf structs.UrbitDocker) error {
	target := urbitPayload.Payload.Value
	if !structs.IsValidVereBits(target) {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "vereBits", Event: "error"}
		time.Sleep(3 * time.Second)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "vereBits", Event: ""}
		return fmt.Errorf("unsupported vere width %d for %s (expected 32 or 64)", target, patp)
	}
	if shipConf.EffectiveVereBits() == target {
		zap.L().Info(fmt.Sprintf("%s is already running %d-bit vere", patp, target))
		return nil
	}
	return migrateVereBits(patp, shipConf, target)
}

func setShipVereBits(patp string, bits int) error {
	return config.UpdateUrbitConfigForPier(patp, func(shipConf *structs.UrbitDocker) {
		shipConf.VereBits = bits
	})
}

// migrateVereBits stops the ship cleanly, boots it once with the target-width
// binary (which migrates the snapshot in place), then restores its power state.
func migrateVereBits(patp string, shipConf structs.UrbitDocker, target int) error {
	const transitionType = "vereBits"
	done, err := beginShipMaintenance(patp, transitionType)
	if err != nil {
		return err
	}
	defer done()

	previousBits := shipConf.EffectiveVereBits()
	zap.L().Info(fmt.Sprintf("Switching %s from %d-bit to %d-bit vere", patp, previousBits, target))
	var (
		previousBootStatus    = shipConf.BootStatus
		previousDesiredStatus string
		shouldRestart         bool
		maintenanceChanged    bool
		revertBitsOnError     bool
	)
	migrateError := func(err error) error {
		if revertBitsOnError {
			if revertErr := setShipVereBits(patp, previousBits); revertErr != nil {
				zap.L().Warn(fmt.Sprintf("Failed to restore %s to %d-bit vere after migration error: %v", patp, previousBits, revertErr))
			}
		}
		if maintenanceChanged {
			restoreAfterMaintenanceError(patp, previousBootStatus, previousDesiredStatus, shouldRestart)
		}
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: transitionType, Event: "error"}
		return err
	}
	defer func() {
		time.Sleep(3 * time.Second)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: transitionType, Event: ""}
	}()
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: transitionType, Event: "loading"}

	statuses, err := docker.GetShipStatus([]string{patp})
	if err != nil {
		return migrateError(fmt.Errorf("Failed to get ship status for %s: %v", patp, err))
	}
	status, exists := statuses[patp]
	if !exists {
		return migrateError(fmt.Errorf("Failed to get ship status for %s: status doesn't exist!", patp))
	}
	isRunning := strings.Contains(status, "Up")
	previousDesiredStatus = currentDesiredStatus(patp, status, previousBootStatus)
	shouldRestart = isRunning || previousDesiredStatus == "running" || previousBootStatus == "boot"
	// prevent die/stop watchers from restarting the ship while maintenance exits are expected
	updateDesiredContainerStatus(patp, "stopped")
	maintenanceChanged = true
	if isRunning {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: transitionType, Event: "stopping"}
		if err := click.BarExit(patp); err != nil {
			zap.L().Error(fmt.Sprintf("Failed to stop ship with |exit for vere migration %s: %v", patp, err))
			if err = docker.StopContainerByName(patp); err != nil {
				return migrateError(fmt.Errorf("Failed to stop ship for vere migration %s: %v", patp, err))
			}
		}
		if err := WaitCompleteWithTimeout(patp, 10*time.Minute); err != nil {
			return migrateError(err)
		}
	}

	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: transitionType, Event: "migrating"}
	if err := setShipVereBits(patp, target); err != nil {
		return migrateError(fmt.Errorf("Failed to update %s urbit config to %d-bit vere: %v", patp, target, err))
	}
	revertBitsOnError = true
	if err := setShipBootStatus(patp, "migrate"); err != nil {
		return migrateError(fmt.Errorf("Failed to update %s urbit config to migrate: %v", patp, err))
	}
	if err := startShipWithDesiredStatus(patp, "stopped"); err != nil {
		return migrateError(fmt.Errorf("Failed to start vere migration for %s: %v", patp, err))
	}
	zap.L().Info(fmt.Sprintf("Waiting for %d-bit vere migration to complete for %s", target, patp))
	if err := WaitCompleteWithTimeout(patp, 6*time.Hour); err != nil {
		return migrateError(err)
	}
	exitCode, err := docker.GetContainerExitCode(patp)
	if err != nil {
		return migrateError(fmt.Errorf("Failed to read vere migration result for %s: %v", patp, err))
	}
	if exitCode != 0 {
		return migrateError(fmt.Errorf("Vere migration for %s exited with code %d, ship stays on %d-bit (see migrate.log in the pier volume)", patp, exitCode, previousBits))
	}
	// the pier is now on the target width; a failure from here on must not undo that
	revertBitsOnError = false
	zap.L().Info(fmt.Sprintf("%s migrated to %d-bit vere", patp, target))

	if shouldRestart {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: transitionType, Event: "starting"}
		updateDesiredContainerStatus(patp, "running")
		if err := setShipBootStatus(patp, "boot"); err != nil {
			return migrateError(fmt.Errorf("Failed to update %s urbit config to boot: %v", patp, err))
		}
		if err := startShipWithDesiredStatus(patp, "running"); err != nil {
			return migrateError(fmt.Errorf("Failed to restart %s after vere migration: %v", patp, err))
		}
	} else {
		if err := setShipBootStatus(patp, docker.PersistentBootStatusAfterContainerBuild(previousBootStatus)); err != nil {
			return migrateError(fmt.Errorf("Failed to restore %s boot status after vere migration: %v", patp, err))
		}
		updateDesiredContainerStatus(patp, "stopped")
	}
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: transitionType, Event: "success"}
	return nil
}

func schedulePack(patp string, urbitPayload structs.WsUrbitPayload, shipConf structs.UrbitDocker) error {
	frequency := urbitPayload.Payload.Frequency
	// frequency not 0
	if frequency < 1 {
		return fmt.Errorf("pack frequency cannot be 0!")
	}
	intervalType := urbitPayload.Payload.IntervalType
	switch intervalType {
	case "month", "week", "day":
		shipConf.MeldTime = urbitPayload.Payload.Time
		shipConf.MeldSchedule = true
		shipConf.MeldScheduleType = intervalType
		shipConf.MeldFrequency = frequency
		shipConf.MeldDay = urbitPayload.Payload.Day
		shipConf.MeldDate = urbitPayload.Payload.Date
		update := make(map[string]structs.UrbitDocker)
		update[patp] = shipConf
		if err := config.UpdateUrbitConfig(update); err != nil {
			return fmt.Errorf("Failed to update pack schedule: %v", err)
		}
	default:
		return fmt.Errorf("Schedule pack unknown interval type: %v", intervalType)
	}
	broadcast.SchedulePackBus <- "schedule"
	return nil
}

func pausePackSchedule(patp string, urbitPayload structs.WsUrbitPayload, shipConf structs.UrbitDocker) error {
	shipConf.MeldSchedule = false
	update := make(map[string]structs.UrbitDocker)
	update[patp] = shipConf
	if err := config.UpdateUrbitConfig(update); err != nil {
		return fmt.Errorf("Failed to pause pack schedule: %v", err)
	}
	return nil
}

func setNewMaxPierSize(patp string, urbitPayload structs.WsUrbitPayload, shipConf structs.UrbitDocker) error {
	newLimit := urbitPayload.Payload.Value
	if newLimit < 0 {
		return fmt.Errorf("size limit cannot be negative")
	}
	shipConf.SizeLimit = urbitPayload.Payload.Value
	update := make(map[string]structs.UrbitDocker)
	update[patp] = shipConf
	if err := config.UpdateUrbitConfig(update); err != nil {
		return fmt.Errorf("Failed to set new size limit for %s: %v", patp, err)
	}
	return nil
}

func rollChopPier(patp string, shipConf structs.UrbitDocker) error {
	return performChop(patp, shipConf, "rollChop", true, false)
}

func performChop(patp string, shipConf structs.UrbitDocker, transitionType string, rollBeforeChop bool, autoTriggered bool) error {
	done, err := beginShipMaintenance(patp, transitionType)
	if err != nil {
		if !sameMaintenance(err, transitionType) {
			docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: transitionType, Event: "error: " + err.Error()}
		}
		return err
	}
	defer done()

	zap.L().Info(fmt.Sprintf("Chop called for %s", patp))
	var (
		previousBootStatus    = shipConf.BootStatus
		previousDesiredStatus string
		shouldRestart         bool
		maintenanceChanged    bool
	)
	chopError := func(err error) error {
		if maintenanceChanged {
			restoreAfterMaintenanceError(patp, previousBootStatus, previousDesiredStatus, shouldRestart)
		}
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: transitionType, Event: "error: " + err.Error()}
		return err
	}

	ship, err := docker.FindContainer(patp)
	if err != nil {
		return chopError(err)
	}
	isRunning := ship.State == "running"
	previousDesiredStatus = currentDesiredStatus(patp, ship.Status, previousBootStatus)
	shouldRestart = isRunning || previousDesiredStatus == "running" || previousBootStatus == "boot"
	// prevent die/stop watchers from restarting the ship while maintenance exits are expected
	if containerState, exists := config.GetContainerState()[patp]; exists {
		containerState.DesiredStatus = "stopped"
		config.UpdateContainerState(patp, containerState)
	}
	maintenanceChanged = true
	if isRunning {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: transitionType, Event: "stopping"}
		if err := click.BarExit(patp); err != nil {
			zap.L().Error(fmt.Sprintf("Failed to stop ship with |exit for chop %s: %v", patp, err))
			if err = docker.StopContainerByName(patp); err != nil {
				return chopError(fmt.Errorf("Failed to stop ship for chop %s: %v", patp, err))
			}
		}
		if _, err := docker.WaitForExit(ship.ID, 10*time.Minute); err != nil {
			return chopError(err)
		}
	}

	bootStatus := "chop"
	if rollBeforeChop {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: transitionType, Event: "rolling & chopping"}
		zap.L().Info(fmt.Sprintf("Attempting roll & chop for %s", patp))
		bootStatus = "rollchop"
	} else {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: transitionType, Event: "chopping"}
		zap.L().Info(fmt.Sprintf("Attempting to chop %s", patp))
	}

	if err := setShipBootStatus(patp, bootStatus); err != nil {
		return chopError(fmt.Errorf("Failed to update %s urbit config to %s: %v", patp, bootStatus, err))
	}
	maintenance, err := docker.StartContainer(patp, "vere")
	if err != nil {
		return chopError(fmt.Errorf("failed to start %s for %s: %w", bootStatus, patp, err))
	}
	maintenance.DesiredStatus = "stopped"
	config.UpdateContainerState(patp, maintenance)
	exitCode, err := docker.WaitForExit(maintenance.ID, 2*time.Hour)
	if err != nil {
		return chopError(err)
	}
	if exitCode != 0 {
		return chopError(fmt.Errorf("%s for %s exited with status %d; see chop.log", bootStatus, patp, exitCode))
	}

	if shouldRestart {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: transitionType, Event: "starting"}
		if containerState, exists := config.GetContainerState()[patp]; exists {
			containerState.DesiredStatus = "running"
			config.UpdateContainerState(patp, containerState)
		}
		if err := setShipBootStatus(patp, "boot"); err != nil {
			return chopError(fmt.Errorf("Failed to update %s urbit config to boot: %v", patp, err))
		}
		if err := startShipWithDesiredStatus(patp, "running"); err != nil {
			return chopError(fmt.Errorf("Failed to restart %s after %s: %v", patp, bootStatus, err))
		}
	} else {
		if err := setShipBootStatus(patp, docker.PersistentBootStatusAfterContainerBuild(previousBootStatus)); err != nil {
			return chopError(fmt.Errorf("Failed to restore %s boot status after %s: %v", patp, bootStatus, err))
		}
		updateDesiredContainerStatus(patp, "stopped")
	}

	postChopSize := int64(docker.ForceUpdateContainerStats(patp).DiskUsage / (1 << 30))
	if autoTriggered {
		if err := normalizeAutoChopLimit(patp, postChopSize); err != nil {
			zap.L().Warn(fmt.Sprintf("Failed to normalize auto chop limit for %s: %v", patp, err))
		}
	}
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: transitionType, Event: "success"}
	time.Sleep(3 * time.Second)
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: transitionType}
	return nil
}

func normalizeAutoChopLimit(patp string, currentSizeGB int64) error {
	if err := config.LoadUrbitConfig(patp); err != nil {
		return fmt.Errorf("failed to load fresh urbit config: %w", err)
	}
	shipConf := config.UrbitConf(patp)
	if shipConf.SizeLimit == 0 || int64(shipConf.SizeLimit) > currentSizeGB {
		return nil
	}
	shipConf.SizeLimit = int(currentSizeGB + 1)
	update := map[string]structs.UrbitDocker{patp: shipConf}
	if err := config.UpdateUrbitConfig(update); err != nil {
		return fmt.Errorf("failed to update size limit: %w", err)
	}
	zap.L().Warn(fmt.Sprintf("Auto chop raised %s size limit to %d GB after chop completed at %d GB", patp, shipConf.SizeLimit, currentSizeGB))
	return nil
}

func handleLocalToggleBackup(patp string, shipConf structs.UrbitDocker) error {
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "localTlonBackupsEnabled", Event: "loading"}
	defer func() {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "localTlonBackupsEnabled", Event: ""}
	}()
	update := make(map[string]structs.UrbitDocker)
	shipConf.LocalTlonBackup = !shipConf.LocalTlonBackup
	update[patp] = shipConf
	if err := config.UpdateUrbitConfig(update); err != nil {
		return fmt.Errorf("Couldn't set local backups: %v", err)
	}
	return nil
}

func handleStartramToggleBackup(patp string, shipConf structs.UrbitDocker) error {
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "remoteTlonBackupsEnabled", Event: "loading"}
	defer func() {
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "remoteTlonBackupsEnabled", Event: ""}
	}()
	update := make(map[string]structs.UrbitDocker)
	shipConf.RemoteTlonBackup = !shipConf.RemoteTlonBackup
	update[patp] = shipConf
	if err := config.UpdateUrbitConfig(update); err != nil {
		return fmt.Errorf("Couldn't set remote backups: %v", err)
	}
	return nil
}

func handleLocalBackup(patp string) error {
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "localTlonBackup", Event: "loading"}
	defer func() {
		time.Sleep(3 * time.Second)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "localTlonBackup", Event: ""}
	}()
	shipBackupDir := filepath.Join(BackupDir, patp)
	if err := os.MkdirAll(shipBackupDir, 0755); err != nil {
		text := fmt.Sprintf("failed to create backup directory for %v: %v", patp, err)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "localTlonBackup", Event: text}
		return fmt.Errorf("%s", text)
	}
	shipBackupDirDaily := filepath.Join(shipBackupDir, "daily")
	shipBackupDirWeekly := filepath.Join(shipBackupDir, "weekly")
	shipBackupDirMonthly := filepath.Join(shipBackupDir, "monthly")
	if err := os.MkdirAll(shipBackupDirDaily, 0755); err != nil {
		text := fmt.Sprintf("failed to create backup directory for %v: %v", patp, err)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "localTlonBackup", Event: text}
		return fmt.Errorf("%s", text)
	}
	if err := os.MkdirAll(shipBackupDirWeekly, 0755); err != nil {
		text := fmt.Sprintf("failed to create backup directory for %v: %v", patp, err)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "localTlonBackup", Event: text}
		return fmt.Errorf("%s", text)
	}
	if err := os.MkdirAll(shipBackupDirMonthly, 0755); err != nil {
		text := fmt.Sprintf("failed to create backup directory for %v: %v", patp, err)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "localTlonBackup", Event: text}
		return fmt.Errorf("%s", text)
	}
	if err := backups.CreateBackup(patp, shipBackupDirDaily, shipBackupDirWeekly, shipBackupDirMonthly); err != nil {
		text := fmt.Sprintf("failed to backup tlon for %v: %v", patp, err)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "localTlonBackup", Event: text}
		return fmt.Errorf("%s", text)
	}
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "localTlonBackup", Event: "success"}
	return nil
}

func handleScheduleLocalBackup(patp string, urbitPayload structs.WsUrbitPayload, shipConf structs.UrbitDocker) error {
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "localTlonBackupSchedule", Event: "loading"}
	defer func() {
		time.Sleep(3 * time.Second)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "localTlonBackupSchedule", Event: ""}
	}()
	backupTime := urbitPayload.Payload.BackupTime
	update := make(map[string]structs.UrbitDocker)
	if len(backupTime) != 4 {
		text := "invalid time format"
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "localTlonBackupSchedule", Event: text}
		return fmt.Errorf("%s", text)
	}
	shipConf.BackupTime = backupTime
	update[patp] = shipConf
	if err := config.UpdateUrbitConfig(update); err != nil {
		text := fmt.Sprintf("couldn't update urbit config: %v", err)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "localTlonBackupSchedule", Event: text}
		return fmt.Errorf("%s", text)
	}
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "localTlonBackupSchedule", Event: "success"}
	return nil
}

func handleRestoreTlonBackup(patp string, urbitPayload structs.WsUrbitPayload, shipConf structs.UrbitDocker) error {
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "handleRestoreTlonBackup", Event: "loading"}
	defer func() {
		time.Sleep(3 * time.Second)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "handleRestoreTlonBackup", Event: ""}
	}()
	remote := urbitPayload.Payload.Remote
	if err := startram.RestoreBackup(patp, remote, urbitPayload.Payload.Timestamp, urbitPayload.Payload.MD5, false, urbitPayload.Payload.BakType); err != nil {
		text := fmt.Sprintf("failed to restore backup for %s: %v", patp, err)
		docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "handleRestoreTlonBackup", Event: text}
		return fmt.Errorf("%s", text)
	}
	docker.UTransBus <- structs.UrbitTransition{Patp: patp, Type: "handleRestoreTlonBackup", Event: "success"}
	return nil
}
