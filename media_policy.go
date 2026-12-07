package main

import (
	"context"
	"errors"
	"github.com/beilunyang/openhongguo/sdk/model"
)

const maxMediaDuration = 600
const maxPackageBytes int64 = 1 << 30

func validateMediaPolicy(pb *model.Playback, stream model.Stream) error {
	if pb.DurationSeconds > maxMediaDuration {
		return errors.New("单集时长超过当前支持的10分钟上限，未截断视频")
	}
	if stream.Size > maxMediaBytes {
		return errors.New("当前画质源文件超过512MiB上限，请手动选择较低画质")
	}
	return nil
}

func mediaReservation(pb *model.Playback, stream model.Stream) int64 {
	// Working output plus its publication copy; source bytes have a separate budget.
	estimate := max(stream.Size, int64(max(pb.DurationSeconds, 30))*420000)
	return min(maxPackageBytes, max(int64(32<<20), estimate*2+8<<20))
}

// Only reservations actually held by this request can offset a new asset charge.
func (m *mediaCoordinator) entryAdmissionLocked(ctx context.Context, previous, desired int64, bg bool) bool {
	var credit int64
	if ticket, _ := ctx.Value(reservationKey{}).(*reservationTicket); ticket != nil {
		credit = ticket.remaining
	}
	need := max(int64(0), desired-previous-credit)
	working := m.reserved
	for _, e := range m.files {
		if e.active {
			working += e.size
		}
	}
	if working+max(int64(0), desired-credit) > m.limits().Temp {
		return false
	}
	return m.admitLocked(need, bg)
}
