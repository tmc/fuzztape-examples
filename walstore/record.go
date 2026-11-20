package walstore

import (
	"bufio"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
)

// Record kinds.
const (
	kindSet    = 1
	kindDelete = 2
)

// crcLen is the length of the trailing checksum.
const crcLen = 4

// maxRecordSize is the largest key+value payload a record may declare.
// It bounds allocation even if a segment's size is large and a corrupt
// varint claims a huge length before the checksum can be verified.
const maxRecordSize = 64 << 20

// skipRecordLenCheck is a test hook for the allocation-budget canary.
var skipRecordLenCheck bool

// A record is one logged mutation: a key set to a value, or a key
// deleted. A delete is logged rather than applied in place because
// the log is append-only, and a key deleted in a newer segment must
// go on shadowing the value an older segment still holds.
type record struct {
	kind  byte
	key   string
	value string
}

// appendRecord appends the encoding of r to dst:
//
//	kind | keyLen | valLen | key | value | crc
//
// The lengths are uvarints and the checksum is a little-endian CRC-32
// of every byte before it.
//
// The checksum trails the record because it covers the record, which
// is also the reason it cannot vouch for the two lengths that precede
// it: a reader has to decide how many bytes to read before it has
// read the checksum that would tell it whether that decision was
// sound.
func appendRecord(dst []byte, r record) []byte {
	start := len(dst)
	dst = append(dst, r.kind)
	dst = binary.AppendUvarint(dst, uint64(len(r.key)))
	dst = binary.AppendUvarint(dst, uint64(len(r.value)))
	dst = append(dst, r.key...)
	dst = append(dst, r.value...)
	return binary.LittleEndian.AppendUint32(dst, crc32.ChecksumIEEE(dst[start:]))
}

// errTorn reports a record the segment ends part way through. For the
// last record of the last segment that is the ordinary result of a
// crash, and means the record was never acknowledged; anywhere else
// it means the log has a hole in it.
var errTorn = errors.New("walstore: torn record")

// errCorrupt reports a record whose checksum does not match its
// contents.
var errCorrupt = errors.New("walstore: corrupt record")

// A logReader decodes the records of one segment, in order.
type logReader struct {
	br   *bufio.Reader
	off  int64 // bytes consumed by the records returned so far
	size int64 // bytes in the segment
}

// newLogReader returns a reader over a segment of size bytes.
func newLogReader(r io.Reader, size int64) *logReader {
	return &logReader{br: bufio.NewReader(r), size: size}
}

// offset returns the offset just past the last record
// [logReader.next] returned, which after a torn or corrupt record is
// the offset that record began at. It is where the log stops being
// trustworthy, and so where a recovering writer should carry on from.
func (r *logReader) offset() int64 { return r.off }

// next returns the next record. It reports [io.EOF] at a clean end of
// the segment, errTorn if the segment ends part way through a record,
// and errCorrupt if a record's checksum does not match its contents.
func (r *logReader) next() (record, error) {
	head := make([]byte, 0, 1+2*binary.MaxVarintLen64)
	kind, err := r.br.ReadByte()
	if err == io.EOF {
		return record{}, io.EOF
	} else if err != nil {
		return record{}, err
	}
	head = append(head, kind)

	keyLen, head, err := readUvarint(r.br, head)
	if err != nil {
		return record{}, err
	}
	valLen, head, err := readUvarint(r.br, head)
	if err != nil {
		return record{}, err
	}

	if !skipRecordLenCheck {
		rem := r.size - r.off - int64(len(head))
		if rem < crcLen {
			return record{}, errTorn
		}
		avail := uint64(rem - crcLen)
		if keyLen > avail || valLen > avail-keyLen {
			return record{}, errTorn
		}
		if keyLen > maxRecordSize || valLen > maxRecordSize-keyLen {
			return record{}, errCorrupt
		}
	}

	body := make([]byte, keyLen+valLen+crcLen)
	if _, err := io.ReadFull(r.br, body); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return record{}, errTorn
		}
		return record{}, err
	}

	crc := crc32.NewIEEE()
	crc.Write(head)
	crc.Write(body[:len(body)-crcLen])
	if crc.Sum32() != binary.LittleEndian.Uint32(body[len(body)-crcLen:]) {
		return record{}, errCorrupt
	}
	if kind != kindSet && kind != kindDelete {
		return record{}, errCorrupt
	}

	r.off += int64(len(head)) + int64(len(body))
	return record{
		kind:  kind,
		key:   string(body[:keyLen]),
		value: string(body[keyLen : keyLen+valLen]),
	}, nil
}

// readUvarint reads one uvarint, appending the bytes it consumed to
// head so that they can be fed to the checksum. Reading it byte by
// byte rather than with [binary.ReadUvarint] is what makes the number
// of bytes consumed available, and the record length along with it.
func readUvarint(br *bufio.Reader, head []byte) (uint64, []byte, error) {
	var v uint64
	var shift uint
	for i := 0; ; i++ {
		b, err := br.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return 0, head, errTorn
			}
			return 0, head, err
		}
		head = append(head, b)
		if b < 0x80 {
			if i >= binary.MaxVarintLen64 || (i == binary.MaxVarintLen64-1 && b > 1) {
				return 0, head, errCorrupt
			}
			return v | uint64(b)<<shift, head, nil
		}
		v |= uint64(b&0x7f) << shift
		shift += 7
	}
}
