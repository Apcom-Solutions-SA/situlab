// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

// Sauvegarde CHIFFRÉE des réglages vers lab.apcom (1.24.3, lab ≥ 2.2.0). SECONDE destination (en plus des
// .slbak locaux) : une copie chiffrée de l'environnement complet (réglages, dépôts, connexions, trousseau
// ré-enveloppé) poussée vers lab, listée sur la page profil du membre.
//
// PRINCIPE DE SÉCURITÉ (non négociable) : l'agent ne lit JAMAIS le contenu. Le blob est chiffré CÔTÉ
// SituLab avant l'envoi ; lab stocke du chiffré opaque (jamais la clé, jamais le clair). Le déchiffrement
// se fait EXCLUSIVEMENT dans le cœur, jamais sur un chemin accessible à l'agent. Aucune opération démon /
// CLI / MCP n'expose ces verbes : push/list/restore sont CŒUR ↔ lab, pilotés par la fenêtre.
//
// CLÉ : le blob réutilise le format .slbak (keyring.BuildExport/MakeBundle), scellé sous le SECRET DU JETON
// WebDAV — un secret que l'utilisateur re-détient après un crash (il régénère son jeton depuis son profil
// lab). La clé n'est pas stockée dans lab : elle est RECONSTRUITE par SituLab à partir du jeton. Ce choix
// (jeton seul, sans phrase de passe) est imposé par la cadence automatique 30 min : un push de fond ne peut
// pas réclamer de saisie humaine.

package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"situlab/internal/config"
	"situlab/internal/keyring"
)

const labBackupMaxBytes = 10 << 20 // 10 Mio : plafond de blob côté lab (contrat 2.2.0)

// LabBackupPushResult : issue d'un push de sauvegarde des réglages vers lab. Skipped = rien n'avait changé
// depuis la dernière sauvegarde (aucun octet envoyé).
type LabBackupPushResult struct {
	Conn      string `json:"conn"`
	ID        string `json:"id,omitempty"`
	Filename  string `json:"filename,omitempty"`
	Size      int64  `json:"size,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
	Kept      int    `json:"kept,omitempty"`
	Purged    int    `json:"purged,omitempty"`
	Keep      int    `json:"keep,omitempty"`
	Skipped   bool   `json:"skipped,omitempty"`
}

// LabBackupItem : une sauvegarde listée (métadonnées seules — aucun contenu).
type LabBackupItem struct {
	ID        string `json:"id"`
	Filename  string `json:"filename"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
}

// LabBackupIndex : liste des sauvegardes d'un membre (plus récente d'abord), avec la rétention lab.
type LabBackupIndex struct {
	Conn    string          `json:"conn"`
	Count   int             `json:"count"`
	Keep    int             `json:"keep"`
	Backups []LabBackupItem `json:"backups"`
}

// LabBackupRestoreResult : issue d'une récupération (download + déchiffrement cœur + application).
type LabBackupRestoreResult struct {
	Conn       string   `json:"conn"`
	ID         string   `json:"id"`
	Size       int64    `json:"size"`
	SHA256     string   `json:"sha256,omitempty"`
	Categories []string `json:"categories,omitempty"`
}

// sha256Hex renvoie l'empreinte hexadécimale d'un blob (intégrité).
func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// settingsFingerprint : empreinte du CLAIR (config exportable + trousseau brut sur disque) pour sauter un
// push si rien n'a changé. Le chiffré change à chaque fois (sel/nonce aléatoires) : on ne peut pas s'y
// fier ; on hache le clair en amont.
func settingsFingerprint(cfgBytes []byte) string {
	h := sha256.New()
	h.Write(cfgBytes)
	if kr, err := os.ReadFile(keyring.Path()); err == nil {
		h.Write(kr)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// SettingsBackupCfg renvoie le réglage courant de la sauvegarde des réglages vers lab (jamais nil).
func (s *Service) SettingsBackupCfg() config.SettingsBackupCfg {
	cur, err := config.Load()
	if err != nil || cur.SettingsBackup == nil {
		return config.SettingsBackupCfg{}
	}
	return *cur.SettingsBackup
}

// SetSettingsBackup active/désactive la sauvegarde des réglages vers lab et fixe la connexion WebDAV de
// destination. FENÊTRE uniquement. N'envoie rien ; le push se fait par la cadence ou un geste manuel.
func (s *Service) SetSettingsBackup(conn string, enabled bool) error {
	if err := s.assertWritable(); err != nil {
		return err
	}
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	cur, err := config.Load()
	if err != nil {
		return err
	}
	if cur.SettingsBackup == nil {
		cur.SettingsBackup = &config.SettingsBackupCfg{}
	}
	cur.SettingsBackup.Enabled = enabled
	if strings.TrimSpace(conn) != "" {
		cur.SettingsBackup.Conn = strings.TrimSpace(conn)
	}
	if err := cur.Save(); err != nil {
		return err
	}
	s.publish(cur)
	return nil
}

// LabBackupPush pousse une copie chiffrée de l'environnement complet vers lab. name = libellé d'affichage
// (assaini côté lab). force=false saute si rien n'a changé depuis le dernier push. conn vide = connexion
// configurée (SettingsBackup.Conn). Nécessite une session déverrouillée (DEK pour sceller le trousseau).
func (s *Service) LabBackupPush(conn, name string, force bool) (*LabBackupPushResult, error) {
	dek, err := s.sessionDEK()
	if err != nil {
		return nil, err
	}
	defer zero(dek)
	cur, err := config.Load()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(conn) == "" && cur.SettingsBackup != nil {
		conn = cur.SettingsBackup.Conn
	}
	sc, base, user, pass, err := s.labdataConnBase(conn)
	if err != nil {
		return nil, err
	}
	cats := normalizeCats(nil) // environnement complet
	subset, keepIDs := buildConfigSubset(cur, cats)
	cfgBytes, err := json.Marshal(subset)
	if err != nil {
		return nil, err
	}
	fp := settingsFingerprint(cfgBytes)
	if !force && cur.SettingsBackup != nil && cur.SettingsBackup.LastHash == fp && cur.SettingsBackup.LastRun != "" {
		return &LabBackupPushResult{Conn: sc.Name, Skipped: true}, nil
	}
	kr, err := keyring.BuildExport(dek, pass, keepIDs)
	if err != nil {
		return nil, err
	}
	inner, err := keyring.MakeBundle(cfgBytes, cats, kr)
	if err != nil {
		return nil, err
	}
	// Le .slbak porte le Config en CLAIR (non secret mais structurel) : on SCELLE l'intégralité dans une
	// enveloppe opaque avant l'envoi — lab ne doit jamais lire le contenu. Clé = secret du jeton WebDAV.
	blob, err := keyring.SealBlob(pass, inner)
	if err != nil {
		return nil, err
	}
	if len(blob) > labBackupMaxBytes {
		return nil, fmt.Errorf("sauvegarde trop volumineuse (%d octets) : plafond 10 Mio côté lab", len(blob))
	}
	if strings.TrimSpace(name) == "" {
		name = "reglages-" + time.Now().Format("20060102-150405")
	}
	q := url.Values{}
	q.Set("name", name)
	status, _, data, err := labfileDo(http.MethodPost, base, user, pass, "/api/espace/backup?"+q.Encode(), blob, map[string]string{"Content-Type": "application/octet-stream"})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, labfileHTTPError(status, data)
	}
	var echo struct {
		ID        string `json:"id"`
		Filename  string `json:"filename"`
		Size      int64  `json:"size"`
		SHA256    string `json:"sha256"`
		CreatedAt string `json:"created_at"`
		Kept      int    `json:"kept"`
		Purged    int    `json:"purged"`
		Keep      int    `json:"keep"`
	}
	_ = json.Unmarshal(data, &echo)
	local := sha256Hex(blob)
	if echo.SHA256 != "" && !strings.EqualFold(echo.SHA256, local) {
		return nil, errors.New("intégrité : l'empreinte renvoyée par lab ne correspond pas au blob envoyé")
	}
	// Traces non sensibles (dernier push) — on recharge pour ne pas écraser Enabled/Conn.
	s.ioMu.Lock()
	if c2, e := config.Load(); e == nil {
		if c2.SettingsBackup == nil {
			c2.SettingsBackup = &config.SettingsBackupCfg{Conn: sc.Name}
		}
		c2.SettingsBackup.LastRun = time.Now().UTC().Format(time.RFC3339)
		c2.SettingsBackup.LastHash = fp
		c2.SettingsBackup.LastID = echo.ID
		if err := c2.Save(); err == nil {
			s.publish(c2)
		}
	}
	s.ioMu.Unlock()
	return &LabBackupPushResult{
		Conn: sc.Name, ID: echo.ID, Filename: echo.Filename, Size: echo.Size, SHA256: local,
		CreatedAt: echo.CreatedAt, Kept: echo.Kept, Purged: echo.Purged, Keep: echo.Keep,
	}, nil
}

// LabBackupList liste les sauvegardes du membre (métadonnées seules). Lecture seule, cœur ↔ lab.
func (s *Service) LabBackupList(conn string) (*LabBackupIndex, error) {
	cur, err := config.Load()
	if err == nil && strings.TrimSpace(conn) == "" && cur.SettingsBackup != nil {
		conn = cur.SettingsBackup.Conn
	}
	sc, base, user, pass, err := s.labdataConnBase(conn)
	if err != nil {
		return nil, err
	}
	status, _, data, err := labfileDo(http.MethodGet, base, user, pass, "/api/espace/backup", nil, nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, labfileHTTPError(status, data)
	}
	idx := &LabBackupIndex{Conn: sc.Name}
	if err := json.Unmarshal(data, idx); err != nil {
		return nil, fmt.Errorf("liste des sauvegardes illisible : %w", err)
	}
	idx.Conn = sc.Name
	idx.Count = len(idx.Backups)
	return idx, nil
}

// LabBackupRestore télécharge UNE sauvegarde chiffrée, VÉRIFIE son intégrité (sha256/ETag) puis la
// DÉCHIFFRE dans le cœur et l'applique (ImportConfig). La clé est dérivée du jeton WebDAV ; le clair ne
// transite jamais par un chemin agent. Sur un poste configuré : session déverrouillée requise (fusion sous
// la DEK locale, le PIN local ne change pas).
func (s *Service) LabBackupRestore(conn, id string) (*LabBackupRestoreResult, error) {
	if strings.TrimSpace(id) == "" {
		return nil, errors.New("identifiant de sauvegarde requis")
	}
	cur, err := config.Load()
	if err == nil && strings.TrimSpace(conn) == "" && cur.SettingsBackup != nil {
		conn = cur.SettingsBackup.Conn
	}
	sc, base, user, pass, err := s.labdataConnBase(conn)
	if err != nil {
		return nil, err
	}
	status, hdr, data, err := labfileDo(http.MethodGet, base, user, pass, "/api/espace/backup/"+url.PathEscape(id), nil, nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, labfileHTTPError(status, data)
	}
	local := sha256Hex(data)
	if etag := strings.Trim(hdr.Get("ETag"), `"`); etag != "" && !strings.EqualFold(etag, local) {
		return nil, errors.New("intégrité : le blob téléchargé ne correspond pas à son empreinte — restauration refusée")
	}
	// Ouvre l'enveloppe opaque (clé = secret du jeton WebDAV) → récupère le .slbak, puis applique.
	inner, err := keyring.OpenBlob(pass, data)
	if err != nil {
		return nil, fmt.Errorf("déchiffrement de la sauvegarde impossible (jeton WebDAV incorrect ?) : %w", err)
	}
	b, err := keyring.ParseBundle(inner)
	if err != nil {
		return nil, err
	}
	if err := s.ImportConfig(pass, inner); err != nil {
		return nil, err
	}
	return &LabBackupRestoreResult{Conn: sc.Name, ID: id, Size: int64(len(data)), SHA256: local, Categories: normalizeCats(b.Categories)}, nil
}
