package remote

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

// lines reads lines of any length, up to a limit no real answer comes near.
type lines struct{ from *bufio.Reader }

const longestLine = 64 << 20

func newLines(r io.Reader) lines { return lines{bufio.NewReaderSize(r, 64<<10)} }

// next is the next line without its end. The last one may come with io.EOF.
func (l lines) next() ([]byte, error) {
	var line []byte
	for {
		piece, err := l.from.ReadSlice('\n')
		line = append(line, piece...)
		if errors.Is(err, bufio.ErrBufferFull) {
			if len(line) > longestLine {
				return nil, errors.New("the answer has a line that is too long")
			}
			continue
		}
		return bytes.TrimRight(line, "\r\n"), err
	}
}
