package wol

import (
	"net"
	"testing"
	"time"
)

func TestNormalizeMAC(t *testing.T) {
	valid := map[string]string{
		"aa:bb:cc:dd:ee:ff":    "AA:BB:CC:DD:EE:FF",
		"AA-BB-CC-DD-EE-FF":    "AA:BB:CC:DD:EE:FF",
		"aabb.ccdd.eeff":       "AA:BB:CC:DD:EE:FF",
		"  01:02:03:04:05:06 ": "01:02:03:04:05:06",
		"":                     "",
	}
	for in, want := range valid {
		got, err := NormalizeMAC(in)
		if err != nil || got != want {
			t.Errorf("NormalizeMAC(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"aa:bb:cc:dd:ee", "zz:bb:cc:dd:ee:ff", "aa:bb:cc:dd:ee:ff:00:11:22:33:44:55:66:77:88:99:00:11:22:33"} {
		if _, err := NormalizeMAC(in); err == nil {
			t.Errorf("NormalizeMAC(%q) expected error", in)
		}
	}
}

func TestNormalizeBroadcast(t *testing.T) {
	if got, err := NormalizeBroadcast(""); err != nil || got != "" {
		t.Errorf("empty broadcast = %q, %v", got, err)
	}
	if got, err := NormalizeBroadcast(" 192.168.1.255 "); err != nil || got != "192.168.1.255" {
		t.Errorf("valid broadcast = %q, %v", got, err)
	}
	for _, in := range []string{"not-an-ip", "fe80::1", "192.168.1"} {
		if _, err := NormalizeBroadcast(in); err == nil {
			t.Errorf("NormalizeBroadcast(%q) expected error", in)
		}
	}
}

func TestMagicPacket(t *testing.T) {
	mac := net.HardwareAddr{0x01, 0x02, 0x03, 0x04, 0x05, 0x06}
	packet, err := MagicPacket(mac)
	if err != nil {
		t.Fatal(err)
	}
	if len(packet) != 102 {
		t.Fatalf("packet length = %d, want 102", len(packet))
	}
	for i := range 6 {
		if packet[i] != 0xff {
			t.Fatalf("byte %d = %#x, want 0xff", i, packet[i])
		}
	}
	for rep := range 16 {
		off := 6 + rep*6
		if string(packet[off:off+6]) != string(mac) {
			t.Fatalf("repetition %d does not match MAC", rep)
		}
	}
	if _, err := MagicPacket(net.HardwareAddr{1, 2, 3}); err == nil {
		t.Error("expected error for short MAC")
	}
}

func TestSendPacketDeliversMagicPacket(t *testing.T) {
	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Skipf("cannot open UDP listener: %v", err)
	}
	defer listener.Close()
	hw, _ := net.ParseMAC("AA:BB:CC:DD:EE:FF")
	packet, _ := MagicPacket(hw)
	if err := sendPacket(packet, listener.LocalAddr().(*net.UDPAddr)); err != nil {
		t.Fatal(err)
	}
	_ = listener.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 256)
	n, _, err := listener.ReadFromUDP(buf)
	if err != nil {
		t.Fatal(err)
	}
	if n != 102 || string(buf[:n]) != string(packet) {
		t.Fatalf("received %d bytes, does not match magic packet", n)
	}
}

func TestScheduleValidate(t *testing.T) {
	ok := Schedule{Enabled: true, Time: "07:30", Days: []int{1, 5}, TZ: "Europe/Berlin"}
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid schedule rejected: %v", err)
	}
	bad := map[string]Schedule{
		"unpadded hour": {Time: "7:30", Days: []int{1}, TZ: "UTC"},
		"out of range":  {Time: "25:00", Days: []int{1}, TZ: "UTC"},
		"no days":       {Time: "07:30", TZ: "UTC"},
		"day too large": {Time: "07:30", Days: []int{7}, TZ: "UTC"},
		"missing tz":    {Time: "07:30", Days: []int{1}},
		"unknown tz":    {Time: "07:30", Days: []int{1}, TZ: "Mars/Olympus"},
	}
	for name, s := range bad {
		if err := s.Validate(); err == nil {
			t.Errorf("%s: expected validation error", name)
		}
	}
}

func TestScheduleDue(t *testing.T) {
	// 2026-10-12 is a Monday.
	s := Schedule{Enabled: true, Time: "07:30", Days: []int{1}, TZ: "Europe/Berlin"}
	berlin, _ := time.LoadLocation("Europe/Berlin")
	at := func(h, m int) time.Time { return time.Date(2026, 10, 12, h, m, 0, 0, berlin) }

	if due, err := s.Due(at(7, 30), time.Time{}); err != nil || !due {
		t.Errorf("Monday 07:30 Berlin should be due, got %v %v", due, err)
	}
	// same wall-clock time expressed in UTC must still match
	if due, _ := s.Due(at(7, 30).UTC(), time.Time{}); !due {
		t.Error("schedule should be evaluated in its own time zone")
	}
	if due, _ := s.Due(at(7, 31), time.Time{}); due {
		t.Error("07:31 should not be due")
	}
	if due, _ := s.Due(at(7, 30).AddDate(0, 0, 1), time.Time{}); due {
		t.Error("Tuesday should not be due")
	}
	if due, _ := s.Due(at(7, 30), at(7, 30).Add(10*time.Second)); due {
		t.Error("should not fire twice in the same minute")
	}
	if due, _ := s.Due(at(7, 30), at(7, 29)); !due {
		t.Error("should fire when last send was a previous minute")
	}
	disabled := s
	disabled.Enabled = false
	if due, _ := disabled.Due(at(7, 30), time.Time{}); due {
		t.Error("disabled schedule should never be due")
	}
}
