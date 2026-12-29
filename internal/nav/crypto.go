// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package nav

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"strings"
)

const (
	roleSituLab   = "situlab"
	roleExtension = "extension"
)

var b64 = base64.RawURLEncoding.Strict()

// newNonce tire 32 octets, pour une seule connexion.
func newNonce() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return b64.EncodeToString(b)
}

func validNonce(s string) bool {
	b, err := b64.DecodeString(s)
	return err == nil && len(b) == 32
}

// proofText est le texte signé par chaque côté. Le rôle empêche de renvoyer à l'un la preuve de l'autre.
func proofText(role, profile, nonceExt, nonceLab string) string {
	return strings.Join([]string{"situlab-nav", "1", role, profile, nonceExt, nonceLab}, "|")
}

// pairingCode : les six chiffres que l'utilisateur compare, calculés séparément des deux côtés.
func pairingCode(keyExt, keyLab, nonceExt, nonceLab string) string {
	h := sha256.Sum256([]byte(strings.Join([]string{"code", keyExt, keyLab, nonceExt, nonceLab}, "|")))
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(h[:4])%1_000_000)
}

func sign(key *ecdsa.PrivateKey, text string) (string, error) {
	h := sha256.Sum256([]byte(text))
	r, s, err := ecdsa.Sign(rand.Reader, key, h[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return b64.EncodeToString(sig), nil
}

// verify contrôle une signature r||s de 64 octets.
func verify(public, signature, text string) bool {
	key, err := parsePublic(public)
	if err != nil {
		return false
	}
	sig, err := b64.DecodeString(signature)
	if err != nil || len(sig) != 64 {
		return false
	}
	h := sha256.Sum256([]byte(text))
	return ecdsa.Verify(key, h[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:]))
}

// parsePublic lit un point non compressé de 65 octets et refuse un point hors de la courbe.
func parsePublic(s string) (*ecdsa.PublicKey, error) {
	b, err := b64.DecodeString(s)
	if err != nil {
		return nil, err
	}
	if len(b) != 65 {
		return nil, errors.New("clé publique de longueur inattendue")
	}
	return ecdsa.ParseUncompressedPublicKey(elliptic.P256(), b)
}

func encodePublic(key *ecdsa.PrivateKey) (string, error) {
	b, err := key.PublicKey.Bytes()
	if err != nil {
		return "", err
	}
	return b64.EncodeToString(b), nil
}
