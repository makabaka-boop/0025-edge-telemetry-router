package parser

import "hash/crc32"

// ComputeCRC32 returns the IEEE CRC32 checksum of the provided bytes.
func ComputeCRC32(b []byte) uint32 {
	return crc32.ChecksumIEEE(b)
}

// ComputeFieldsCRC returns the deterministic frame CRC for a JSON/binary frame
// whose payload is the canonical (sorted-key) encoding of the given fields.
// It is used by the parsers, tests and the frame generation helper so that all
// parties agree on the checksum for a given logical frame.
func ComputeFieldsCRC(deviceType, deviceID string, seqNo uint32, timestampMS int64, fields map[string]string) uint32 {
	return ComputeFrameCRC(deviceType, deviceID, seqNo, timestampMS, encodeFields(fields))
}

// CRCUnion is the canonical byte ordering for CRC computation over the four
// core frame fields (device type, device id, seq no, timestamp) plus payload.
func ComputeFrameCRC(deviceType, deviceID string, seqNo uint32, timestampMS int64, payload []byte) uint32 {
	h := crc32.NewIEEE()
	h.Write([]byte(deviceType))
	h.Write([]byte{0})
	h.Write([]byte(deviceID))
	h.Write([]byte{0})
	var buf [12]byte
	buf[0] = byte(seqNo >> 24)
	buf[1] = byte(seqNo >> 16)
	buf[2] = byte(seqNo >> 8)
	buf[3] = byte(seqNo)
	buf[4] = byte(uint64(timestampMS) >> 56)
	buf[5] = byte(uint64(timestampMS) >> 48)
	buf[6] = byte(uint64(timestampMS) >> 40)
	buf[7] = byte(uint64(timestampMS) >> 32)
	buf[8] = byte(uint64(timestampMS) >> 24)
	buf[9] = byte(uint64(timestampMS) >> 16)
	buf[10] = byte(uint64(timestampMS) >> 8)
	buf[11] = byte(uint64(timestampMS))
	h.Write(buf[:])
	h.Write(payload)
	return h.Sum32()
}
