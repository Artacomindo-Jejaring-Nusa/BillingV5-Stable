package mikrotik

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/go-routeros/routeros"
)

// CheckIPInSecrets checks if an IP is already assigned in the router's PPP secrets
func CheckIPInSecrets(client *routeros.Client, ipAddress string) (string, error) {
	reply, err := client.Run("/ppp/secret/print", "?remote-address="+ipAddress)
	if err != nil {
		return "", err
	}
	if len(reply.Re) > 0 {
		return reply.Re[0].Map["name"], nil
	}
	return "", nil
}

// GetAllPPPSecrets fetches all PPP secrets from the router
func GetAllPPPSecrets(client *routeros.Client) ([]map[string]string, error) {
	reply, err := client.Run("/ppp/secret/print")
	if err != nil {
		return nil, err
	}
	var secrets []map[string]string
	for _, sentence := range reply.Re {
		secrets = append(secrets, sentence.Map)
	}
	return secrets, nil
}

// GetAllPPPProfiles fetches all PPP profiles from the router
func GetAllPPPProfiles(client *routeros.Client) ([]string, error) {
	reply, err := client.Run("/ppp/profile/print")
	if err != nil {
		return nil, err
	}
	var profiles []string
	for _, sentence := range reply.Re {
		if name, ok := sentence.Map["name"]; ok {
			profiles = append(profiles, name)
		}
	}
	return profiles, nil
}

// GetIPPools fetches all IP pools from the router
func GetIPPools(client *routeros.Client) ([]map[string]string, error) {
	reply, err := client.Run("/ip/pool/print")
	if err != nil {
		return nil, err
	}
	var pools []map[string]string
	for _, sentence := range reply.Re {
		pools = append(pools, sentence.Map)
	}
	return pools, nil
}

// CreatePPPoESecretWithDisabled creates a new PPP secret in the router with explicit disabled parameter
func CreatePPPoESecretWithDisabled(client *routeros.Client, name, password, profile, ipAddress, disabled string) error {
	name = strings.TrimSpace(name)
	profile = strings.TrimSpace(profile)
	ipAddress = strings.TrimSpace(ipAddress)
	disabled = strings.TrimSpace(disabled)
	if disabled == "" {
		disabled = "no"
	}

	args := []string{
		"/ppp/secret/add",
		"=name=" + name,
		"=password=" + password,
		"=profile=" + profile,
		"=disabled=" + disabled,
		"=service=pppoe",
	}
	if ipAddress != "" {
		args = append(args, "=remote-address="+ipAddress)
	}
	_, err := client.RunArgs(args)
	return err
}

// CreatePPPoESecret creates a new PPP secret in the router
func CreatePPPoESecret(client *routeros.Client, name, password, profile, ipAddress string) error {
	return CreatePPPoESecretWithDisabled(client, name, password, profile, ipAddress, "no")
}

// UpdatePPPoESecret updates a PPP secret in the router. Finds the secret by oldName first.
func UpdatePPPoESecret(client *routeros.Client, oldName, newName, password, profile, ipAddress, disabled string) error {
	oldName = strings.TrimSpace(oldName)
	newName = strings.TrimSpace(newName)
	profile = strings.TrimSpace(profile)
	ipAddress = strings.TrimSpace(ipAddress)
	disabled = strings.TrimSpace(disabled)
	if disabled == "" {
		disabled = "no"
	}

	reply, err := client.Run("/ppp/secret/print", "?name="+oldName)
	if err != nil {
		return err
	}
	if len(reply.Re) == 0 {
		// Fallback to create if not found, preserving requested disabled status
		return CreatePPPoESecretWithDisabled(client, newName, password, profile, ipAddress, disabled)
	}

	secretID := reply.Re[0].Map[".id"]
	args := []string{
		"/ppp/secret/set",
		"=.id=" + secretID,
		"=name=" + newName,
		"=password=" + password,
		"=profile=" + profile,
		"=disabled=" + disabled,
	}
	if ipAddress != "" {
		args = append(args, "=remote-address="+ipAddress)
	} else {
		args = append(args, "=remote-address=")
	}
	_, err = client.RunArgs(args)
	return err
}

// DeletePPPoESecret deletes a PPP secret in the router by name
func DeletePPPoESecret(client *routeros.Client, name string) (bool, error) {
	reply, err := client.Run("/ppp/secret/print", "?name="+name)
	if err != nil {
		return false, err
	}
	if len(reply.Re) == 0 {
		return false, nil
	}
	secretID := reply.Re[0].Map[".id"]
	_, err = client.Run("/ppp/secret/remove", "=.id="+secretID)
	if err != nil {
		return false, err
	}
	return true, nil
}

// RemoveActiveConnection disconnects the active PPP session by name
func RemoveActiveConnection(client *routeros.Client, name string) error {
	reply, err := client.Run("/ppp/active/print", "?name="+name)
	if err != nil {
		return err
	}
	if len(reply.Re) == 0 {
		return nil
	}
	activeID := reply.Re[0].Map[".id"]
	_, err = client.Run("/ppp/active/remove", "=.id="+activeID)
	return err
}

// TestConnection tests connection connectivity and retrieves basic information
func TestConnection(host string, port int, username, password string, timeout time.Duration) (string, string, error) {
	address := fmt.Sprintf("%s:%d", host, port)
	conn, err := net.DialTimeout("tcp", address, timeout)
	if err != nil {
		return "", "", err
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(timeout))
	client, err := routeros.NewClient(conn)
	if err != nil {
		return "", "", err
	}
	defer client.Close()

	err = client.Login(username, password)
	if err != nil {
		return "", "", err
	}

	// Fetch system identity
	replyId, err := client.Run("/system/identity/print")
	if err != nil {
		return "", "", err
	}
	identity := "Unknown"
	if len(replyId.Re) > 0 {
		identity = replyId.Re[0].Map["name"]
	}

	// Fetch system resource version
	replyRes, err := client.Run("/system/resource/print")
	if err != nil {
		return "", "", err
	}
	rosVersion := "N/A"
	if len(replyRes.Re) > 0 {
		rosVersion = replyRes.Re[0].Map["version"]
	}

	return identity, rosVersion, nil
}

// PPPoELiveTraffic holds live active session info and traffic rates from RouterOS.
type PPPoELiveTraffic struct {
	Online    bool   `json:"online"`
	Username  string `json:"username"`
	Interface string `json:"interface"`
	Address   string `json:"address"`
	CallerID  string `json:"caller_id"`
	Uptime    string `json:"uptime"`
	Service   string `json:"service"`
	TxBps     int64  `json:"tx_bps"`   // Download toward subscriber
	RxBps     int64  `json:"rx_bps"`   // Upload from subscriber
	TxBytes   int64  `json:"tx_bytes"` // Total downloaded bytes in active session
	RxBytes   int64  `json:"rx_bytes"` // Total uploaded bytes in active session
	Timestamp int64  `json:"timestamp"`
}

// GetPPPoELiveTraffic queries /ppp/active/print and /interface/monitor-traffic once for a PPPoE user.
func GetPPPoELiveTraffic(client *routeros.Client, username string) (*PPPoELiveTraffic, error) {
	nowMs := time.Now().UnixMilli()
	name := strings.TrimSpace(username)
	res := &PPPoELiveTraffic{
		Online:    false,
		Username:  name,
		Timestamp: nowMs,
	}
	if name == "" {
		return res, nil
	}

	activeReply, err := client.Run("/ppp/active/print", "?name="+name)
	if err != nil {
		return nil, err
	}
	if len(activeReply.Re) == 0 {
		return res, nil
	}

	active := activeReply.Re[0].Map
	res.Online = true
	res.Address = active["address"]
	res.CallerID = active["caller-id"]
	res.Uptime = active["uptime"]
	res.Service = active["service"]

	iface := active["interface"]
	if iface == "" {
		iface = fmt.Sprintf("<pppoe-%s>", name)
	}
	res.Interface = iface

	trafficReply, err := client.Run("/interface/monitor-traffic", "=interface="+iface, "=once=")
	if err == nil && len(trafficReply.Re) > 0 {
		t := trafficReply.Re[0].Map
		if tx, err := strconv.ParseInt(t["tx-bits-per-second"], 10, 64); err == nil {
			res.TxBps = tx
		}
		if rx, err := strconv.ParseInt(t["rx-bits-per-second"], 10, 64); err == nil {
			res.RxBps = rx
		}
	}

	// Read cumulative session bytes from the dynamic PPPoE interface
	ifaceReply, err := client.Run("/interface/print", "?name="+iface)
	if err == nil && len(ifaceReply.Re) > 0 {
		ifInfo := ifaceReply.Re[0].Map
		if txBytes, err := strconv.ParseInt(ifInfo["tx-byte"], 10, 64); err == nil {
			res.TxBytes = txBytes
		}
		if rxBytes, err := strconv.ParseInt(ifInfo["rx-byte"], 10, 64); err == nil {
			res.RxBytes = rxBytes
		}
	}

	return res, nil
}
