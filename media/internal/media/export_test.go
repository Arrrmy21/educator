package media

import "io"

// SetMaxBytes lowers the upload limit so tests need not stream 2 GiB.
func (s *Service) SetMaxBytes(n int64) { s.maxBytes = n }

// NewLimitedReader exposes the reader Upload hands to the object store.
func NewLimitedReader(r io.Reader, n int64) io.Reader { return &limitedReader{r: r, left: n} }
