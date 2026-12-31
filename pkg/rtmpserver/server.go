package rtmpserver

import (
	"io"
	"net"
	"regexp"
	"sync"
	"time"

	"github.com/notedit/rtmp/av"
	"github.com/notedit/rtmp/format/rtmp"
	"github.com/rs/zerolog/log"
	"github.com/indiefan/home_assistant_nanit/pkg/baby"
)

// DefaultReadTimeout - a publisher from which no picture, sound or header
// packet has arrived for this long has ended. A stream can stop without a
// sign, for example when the camera loses its network for good. Without a
// limit such a stream counted as running for ever, and nothing asked the
// camera for a new one.
//
// The limit is for packets of the stream, not for any data: a connection
// that carries only other messages gives the viewers nothing either.
//
// The limit is long on purpose. A gap of the network that is shorter
// passes without any loss but a picture that stands still, because the
// connection goes on after it. Ending the stream means asking the camera
// for a new one, and that request can be refused.
const DefaultReadTimeout = 30 * time.Second

// DefaultStartWait - with a stream on demand, a viewer that finds no
// stream is kept waiting for this long while the camera is asked for
// one. The camera needs a few seconds for that when it has a free place.
const DefaultStartWait = 30 * time.Second

// startPoll - how often a viewer that waits looks for its stream
const startPoll = 100 * time.Millisecond

// subscriberWriteTimeout - time limit for writing one packet to a
// subscriber
const subscriberWriteTimeout = 10 * time.Second

type rtmpHandler struct {
	// readTimeout - see DefaultReadTimeout. 0 means no limit.
	readTimeout time.Duration

	// demand - set when the streams run on demand only. Every viewer is
	// reported to it, and a viewer that finds no stream waits for one.
	demand    *baby.Demand
	startWait time.Duration

	babyStateManager  *baby.StateManager
	broadcastersMu    sync.RWMutex
	broadcastersByUID map[string]*broadcaster
}

// StartRTMPServer - Blocking server
//
// readTimeout ends a publisher from which no packet arrives, see
// DefaultReadTimeout. 0 means the default, and a negative value means no
// limit.
//
// allowed names the addresses that may connect, see Allowlist. nil or an
// empty list allows every address.
//
// demand is set when the streams run on demand only, see baby.Demand. nil
// means that they run all the time.
func StartRTMPServer(addr string, babyStateManager *baby.StateManager, readTimeout time.Duration, allowed *Allowlist, demand *baby.Demand) {
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal().Str("addr", addr).Err(err).Msg("Unable to start RTMP server")
		panic(err)
	}

	log.Info().Str("addr", addr).Str("allowed", allowed.String()).Msg("RTMP server started")

	if allowed.Empty() {
		log.Warn().Msg("Any address that reaches the RTMP port can watch a stream or publish one. Set NANIT_RTMP_ALLOWED_IPS to the addresses of the cameras and the viewers")
	}

	handler := newRtmpHandler(babyStateManager)
	handler.demand = demand
	handler.startWait = DefaultStartWait

	if demand != nil {
		log.Info().Msg("The streams run on demand: a camera is asked for its stream when a viewer connects")
	}

	switch {
	case readTimeout == 0:
		handler.readTimeout = DefaultReadTimeout
	case readTimeout > 0:
		handler.readTimeout = readTimeout
	}

	s := rtmp.NewServer()
	s.HandleConn = handler.handleConnection

	for {
		nc, err := lis.Accept()
		if err != nil {
			time.Sleep(time.Second)
			continue
		}

		if !allowed.Allows(nc.RemoteAddr()) {
			log.Warn().Stringer("client_addr", nc.RemoteAddr()).Msg("Refused an RTMP connection from an address that is not in NANIT_RTMP_ALLOWED_IPS")
			nc.Close()
			continue
		}

		go s.HandleNetConn(nc)
	}
}

func newRtmpHandler(babyStateManager *baby.StateManager) *rtmpHandler {
	return &rtmpHandler{
		broadcastersByUID: make(map[string]*broadcaster),
		babyStateManager:  babyStateManager,
	}
}

var rtmpURLRX = regexp.MustCompile(`^/local/([a-z0-9_-]+)$`)

func (s *rtmpHandler) handleConnection(c *rtmp.Conn, nc net.Conn) {
	sublog := log.With().Stringer("client_addr", nc.RemoteAddr()).Logger()

	submatch := rtmpURLRX.FindStringSubmatch(c.URL.Path)
	if len(submatch) != 2 {
		sublog.Warn().Str("path", c.URL.Path).Msg("Invalid RTMP stream requested")
		nc.Close()
		return
	}

	babyUID := submatch[1]
	sublog = sublog.With().Str("baby_uid", babyUID).Logger()

	if c.Publishing {
		sublog.Info().Msg("New stream publisher connected")

		// The publisher takes the place of the one before it when its
		// first packet is there, and not before. A connection that asks
		// to publish and then sends nothing must not end a stream that
		// works.
		first, err := readPacket(c, nc, s.readTimeout)
		if err != nil {
			sublog.Warn().Err(err).Msg("Publisher stream closed before it sent anything")
			nc.Close()
			return
		}

		publisher := s.getNewPublisher(babyUID, nc)
		publisher.broadcast(first)

		err = readPackets(c, nc, publisher, s.readTimeout)

		wasCurrent := s.closePublisher(babyUID, publisher)

		switch {
		case wasCurrent && s.demand != nil && !s.demand.Wanted(babyUID):
			sublog.Info().Msg("Publisher stream closed. Nobody watches, so the camera was asked to stop it")
		case wasCurrent:
			sublog.Warn().Err(err).Msg("Publisher stream closed unexpectedly")
		default:
			sublog.Info().Err(err).Msg("Publisher stream closed. A newer publisher has taken its place")
		}

		nc.Close()

		return
	}

	sublog.Debug().Msg("New stream subscriber connected")

	closeC := c.CloseNotify()

	if s.demand != nil {
		// From here until this viewer has left, its stream is wanted
		leave := s.demand.Enter(babyUID)
		defer leave()
	}

	subscriber, unsubscribe := s.awaitSubscriber(babyUID, closeC)

	if subscriber == nil {
		if s.demand != nil {
			sublog.Warn().Str("waited", s.startWait.String()).Msg("No stream has arrived for this viewer, closing it. The camera is still asked for the stream, so the viewer can connect again")
		} else {
			sublog.Warn().Msg("No stream publisher registered yet, closing subscriber stream")
		}

		nc.Close()
		return
	}

	defer nc.Close()
	defer unsubscribe()

	for {
		select {
		case pkt, open := <-subscriber.pktC:
			if !open {
				if subscriber.tooSlow.Load() {
					sublog.Warn().Msg("Closing subscriber because it did not take the stream fast enough. It can connect again")
				} else {
					sublog.Debug().Msg("Closing subscriber because publisher quit")
				}

				return
			}

			nc.SetWriteDeadline(time.Now().Add(subscriberWriteTimeout))
			if err := c.WritePacket(pkt); err != nil {
				sublog.Debug().Err(err).Msg("Unable to write to stream subscriber, closing it")
				return
			}

		case <-closeC:
			sublog.Debug().Msg("Stream subscriber disconnected")
			return
		}
	}
}

// readDeadliner - what reading from a publisher needs of its network
// connection
type readDeadliner interface {
	SetReadDeadline(t time.Time) error
}

// readPacket reads the next packet of a publisher. With a timeout,
// reading fails when no packet has arrived for that long.
func readPacket(c av.PacketReader, nc readDeadliner, timeout time.Duration) (av.Packet, error) {
	if timeout > 0 {
		nc.SetReadDeadline(time.Now().Add(timeout))
	}

	return c.ReadPacket()
}

// readPackets hands the packets of a publisher to its broadcaster until
// reading fails, and returns that failure. The time limit starts again
// with every packet.
func readPackets(c av.PacketReader, nc readDeadliner, publisher *broadcaster, timeout time.Duration) error {
	for {
		pkt, err := readPacket(c, nc, timeout)
		if err != nil {
			return err
		}

		publisher.broadcast(pkt)
	}
}

// getNewPublisher registers a new publisher for the baby and marks the
// stream as alive. It is called when the first packet of the publisher
// has arrived.
//
// The state of the stream changes under the same lock as the list of
// publishers, here and in closePublisher. A new publisher that comes at
// the moment an old one ends can therefore not be followed by the state
// "ended" of the old one.
//
// conn is the connection of the publisher. It is closed when a newer
// publisher takes its place: the camera has started a new stream then,
// and the old one is of no use any more.
func (s *rtmpHandler) getNewPublisher(babyUID string, conn io.Closer) *broadcaster {
	broadcaster := newBroadcaster(conn, subscriberBufferFor(s.readTimeout))

	s.broadcastersMu.Lock()
	existingBroadcaster, hadExistingBroadcaster := s.broadcastersByUID[babyUID]
	s.broadcastersByUID[babyUID] = broadcaster
	s.babyStateManager.Update(babyUID, *baby.NewState().SetStreamState(baby.StreamState_Alive))
	s.broadcastersMu.Unlock()

	if hadExistingBroadcaster {
		log.Warn().Msg("Baby already has active publisher, closing it and its subscribers")
		existingBroadcaster.closeSubscribers()
		existingBroadcaster.publisher.Close()
	}

	return broadcaster
}

// awaitSubscriber makes a subscriber of the stream of the baby. With
// streams on demand it waits for a stream that is not there yet, until
// one arrives, until the viewer is gone (gone), or for startWait. It
// returns nil when there is no stream.
func (s *rtmpHandler) awaitSubscriber(babyUID string, gone <-chan bool) (*subscriber, func()) {
	subscriber, unsubscribe := s.getNewSubscriber(babyUID)

	if subscriber != nil || s.demand == nil {
		return subscriber, unsubscribe
	}

	deadline := time.NewTimer(s.startWait)
	defer deadline.Stop()

	poll := time.NewTicker(startPoll)
	defer poll.Stop()

	for {
		select {
		case <-gone:
			return nil, nil
		case <-deadline.C:
			return nil, nil
		case <-poll.C:
			if subscriber, unsubscribe := s.getNewSubscriber(babyUID); subscriber != nil {
				return subscriber, unsubscribe
			}
		}
	}
}

func (s *rtmpHandler) getNewSubscriber(babyUID string) (*subscriber, func()) {
	s.broadcastersMu.RLock()
	broadcaster, hasBroadcaster := s.broadcastersByUID[babyUID]
	s.broadcastersMu.RUnlock()

	if !hasBroadcaster {
		return nil, nil
	}

	sub := broadcaster.newSubscriber()

	return sub, func() { broadcaster.unsubscribe(sub) }
}

// closePublisher ends the publisher b. If b was the publisher of the baby
// at that moment, the stream is marked as ended, and the result is true.
// A publisher that a newer one has replaced says nothing about the stream
// when it ends: the newer one sends it.
func (s *rtmpHandler) closePublisher(babyUID string, b *broadcaster) bool {
	s.broadcastersMu.Lock()
	currBroadcaster, hasExistingBroadcaster := s.broadcastersByUID[babyUID]
	wasCurrent := hasExistingBroadcaster && currBroadcaster == b
	if wasCurrent {
		delete(s.broadcastersByUID, babyUID)
		s.babyStateManager.Update(babyUID, *baby.NewState().SetStreamState(baby.StreamState_Unhealthy))
	}
	s.broadcastersMu.Unlock()

	b.closeSubscribers()

	return wasCurrent
}
