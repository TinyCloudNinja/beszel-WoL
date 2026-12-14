// Package wol builds Wake-on-LAN magic packets, sends them over UDP broadcast,
// and decides when a wake schedule is due. It only depends on the standard
// library and x/sys so it can be tested without PocketBase.
package wol

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
	// Embed the IANA zone database. The hub image is scratch-based and has no
	// /usr/share/zoneinfo, so time.LoadLocation would fail without this.
	_ "time/tzdata"
)

const (
	// DefaultBroadcast is the limited broadcast address, used when none is configured.
	DefaultBroadcast = "255.255.255.255"
	// DefaultPort is the conventional WoL UDP port (7 is also common).
	DefaultPort = 9
)

// NormalizeMAC parses a 6-byte MAC address in any common notation
// (aa:bb:cc:dd:ee:ff, aa-bb-cc-dd-ee-ff, aabb.ccdd.eeff) and returns it as
// upper-case colon-separated. An empty input returns an empty string.
func NormalizeMAC(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	hw, err := net.ParseMAC(s)
	if err != nil || len(hw) != 6 {
		return "", fmt.Errorf("invalid MAC address %q, expected a form like AA:BB:CC:DD:EE:FF", s)
	}
	return strings.ToUpper(hw.String()), nil
}

// NormalizeBroadcast checks that s is an IPv4 address and returns it in canonical form.
// An empty input returns an empty string, meaning DefaultBroadcast is used at send time.
func NormalizeBroadcast(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	addr, err := netip.ParseAddr(s)
	if err != nil || !addr.Is4() {
		return "", fmt.Errorf("invalid broadcast address %q, expected an IPv4 address like 192.168.1.255", s)
	}
	return addr.String(), nil
}

// MagicPacket returns the 102-byte WoL payload: six 0xFF bytes followed by
// sixteen repetitions of the target MAC address.
func MagicPacket(mac net.HardwareAddr) ([]byte, error) {
	if len(mac) != 6 {
		return nil, fmt.Errorf("MAC address must be 6 bytes, got %d", len(mac))
	}
	packet := make([]byte, 0, 6+16*6)
	packet = append(packet, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff)
	for range 16 {
		packet = append(packet, mac...)
	}
	return packet, nil
}

// Send broadcasts a magic packet for mac to broadcast on UDP port DefaultPort.
// An empty broadcast uses DefaultBroadcast.
func Send(mac, broadcast string) error {
	hw, err := net.ParseMAC(mac)
	if err != nil {
		return err
	}
	packet, err := MagicPacket(hw)
	if err != nil {
		return err
	}
	if broadcast == "" {
		broadcast = DefaultBroadcast
	}
	target, err := net.ResolveUDPAddr("udp4", net.JoinHostPort(broadcast, strconv.Itoa(DefaultPort)))
	if err != nil {
		return err
	}
	return sendPacket(packet, target)
}

// sendPacket writes packet to target from an ephemeral UDP socket.
func sendPacket(packet []byte, target *net.UDPAddr) error {
	// Broadcast sends need SO_BROADCAST, which the default UDP socket does not set.
	lc := net.ListenConfig{Control: setBroadcast}
	conn, err := lc.ListenPacket(context.Background(), "udp4", ":0")
	if err != nil {
		return err
	}
	defer conn.Close()
	_, err = conn.WriteTo(packet, target)
	return err
}

// Schedule is a recurring wake time for one system. Time is 24-hour HH:MM in
// the zone named by TZ, on the weekdays listed in Days (0 = Sunday).
type Schedule struct {
	Enabled bool   `json:"enabled"`
	Time    string `json:"time"`
	Days    []int  `json:"days"`
	TZ      string `json:"tz"`
}

// Validate reports whether the schedule's fields are usable. Time must be
// canonical HH:MM so that Due's string comparison matches it.
func (s Schedule) Validate() error {
	t, err := time.Parse("15:04", s.Time)
	if err != nil || t.Format("15:04") != s.Time {
		return fmt.Errorf("schedule time %q must be HH:MM", s.Time)
	}
	if len(s.Days) == 0 {
		return errors.New("select at least one day for the schedule")
	}
	for _, d := range s.Days {
		if d < 0 || d > 6 {
			return fmt.Errorf("schedule day %d is out of range 0-6", d)
		}
	}
	if _, err := s.location(); err != nil {
		return err
	}
	return nil
}

// Due reports whether the schedule should fire at now. last is the time of the
// previous send (zero if never); a schedule never fires twice in the same
// minute, so repeated cron ticks are harmless.
func (s Schedule) Due(now, last time.Time) (bool, error) {
	if !s.Enabled {
		return false, nil
	}
	loc, err := s.location()
	if err != nil {
		return false, err
	}
	local := now.In(loc)
	if !slices.Contains(s.Days, int(local.Weekday())) || local.Format("15:04") != s.Time {
		return false, nil
	}
	const minute = "2006-01-02 15:04"
	return last.IsZero() || last.In(loc).Format(minute) != local.Format(minute), nil
}

func (s Schedule) location() (*time.Location, error) {
	if s.TZ == "" {
		return nil, errors.New("schedule time zone is required")
	}
	loc, err := time.LoadLocation(s.TZ)
	if err != nil {
		return nil, fmt.Errorf("unknown time zone %q", s.TZ)
	}
	return loc, nil
}
