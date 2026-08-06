package sandboxexercise

import (
	"crypto/sha256"
	"encoding/binary"
	"math"

	"github.com/nartc/nartctl/internal/protocol"
)

func guestCID(exerciseID protocol.RandomID) uint32 {
	digest := sha256.Sum256([]byte(exerciseID))
	value := uint64(binary.BigEndian.Uint32(digest[:4]))
	return uint32(3 + value%uint64(math.MaxUint32-2))
}
