// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package nav

import (
	"encoding/binary"
	"errors"
	"io"
	"strings"
)

// Hôte natif : le programme que Chromium lance pour parler à SituLab. Un relais sans logique, qui ne lit
// aucun secret, ne garde rien et ne démarre jamais SituLab.

// HostCall dit si ces arguments sont un appel de Chromium, et s'il vient de l'extension SituLab.
func HostCall(args []string) (isHost, allowed bool) {
	if len(args) == 0 || !strings.HasPrefix(args[0], originScheme) {
		return false, false
	}
	return true, args[0] == origin
}

var errNativeSize = errors.New("message natif trop long")

// readNative lit un message de Chromium : longueur sur 32 bits, petit-boutiste, puis le texte.
func readNative(r io.Reader, limit int) ([]byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	n := binary.LittleEndian.Uint32(head[:])
	if uint64(n) > uint64(limit) {
		return nil, errNativeSize
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return b, err
}

func writeNative(w io.Writer, b []byte, limit int) error {
	if len(b) > limit {
		return errNativeSize
	}
	_, err := w.Write(append(binary.LittleEndian.AppendUint32(make([]byte, 0, 4+len(b)), uint32(len(b))), b...))
	return err
}

// Relay recopie les messages entre Chromium et le démon, jusqu'à ce que l'un des deux se ferme.
func Relay(in io.Reader, out io.Writer, c Conn) error {
	end := make(chan error, 2)
	go func() {
		for {
			b, err := readNative(in, MaxFromBrowser)
			if err == nil {
				err = c.Write(b)
			}
			if err != nil {
				end <- err
				return
			}
		}
	}()
	go func() {
		for {
			b, err := c.Read()
			if err == nil {
				err = writeNative(out, b, MaxToBrowser)
			}
			if err != nil {
				end <- err
				return
			}
		}
	}()
	err := <-end
	_ = c.Close()
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}
