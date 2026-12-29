package main

import (
	"os"
	"strconv"
	"sync/atomic"
	"time"
)

const (
	statsPath     = "/tmp/mtun.stats"
	statsInterval = 5 * time.Second
)

// procStats holds per-process counters for the tunnel data path. They are
// incremented only on events (never per byte) and are snapshotted to
// statsPath so the separate web console process can show where packets are
// lost: send errors, TUN write failures, replays, auth failures and
// handshake outcomes.
type procStats struct {
	txPackets     atomic.Uint64
	txErrors      atomic.Uint64
	keepaliveTx   atomic.Uint64
	rxPackets     atomic.Uint64
	rxReplay      atomic.Uint64
	rxAuthFail    atomic.Uint64
	rxNoSession   atomic.Uint64
	rxBad         atomic.Uint64
	tunWriteErr   atomic.Uint64
	handshakeOK   atomic.Uint64
	handshakeFail atomic.Uint64
	started       atomic.Int64 // unix seconds
}

var stats procStats

// startStatsWriter starts the periodic snapshot writer. Safe to call once per
// process (client, server); the web console only reads the file.
func startStatsWriter(role string) {
	start := time.Now().Unix()
	stats.started.Store(start)
	go func() {
		t := time.NewTicker(statsInterval)
		defer t.Stop()
		for {
			writeStatsSnapshot(role)
			<-t.C
		}
	}()
}

func writeStatsSnapshot(role string) {
	b := make([]byte, 0, 384)
	add := func(k string, v uint64) {
		b = append(b, k...)
		b = append(b, '=')
		b = strconv.AppendUint(b, v, 10)
		b = append(b, '\n')
	}
	b = append(b, "role="...)
	b = append(b, role...)
	b = append(b, '\n')
	add("pid", uint64(os.Getpid()))
	add("started", uint64(stats.started.Load()))
	add("updated", uint64(time.Now().Unix()))
	add("tx_packets", stats.txPackets.Load())
	add("tx_errors", stats.txErrors.Load())
	add("keepalive_tx", stats.keepaliveTx.Load())
	add("rx_packets", stats.rxPackets.Load())
	add("rx_replay", stats.rxReplay.Load())
	add("rx_auth_fail", stats.rxAuthFail.Load())
	add("rx_no_session", stats.rxNoSession.Load())
	add("rx_bad", stats.rxBad.Load())
	add("tun_write_err", stats.tunWriteErr.Load())
	add("handshake_ok", stats.handshakeOK.Load())
	add("handshake_timeout", stats.handshakeFail.Load())

	tmp := statsPath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, statsPath)
}
