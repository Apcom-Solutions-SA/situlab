// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

// Sauvegarde « sans secret » des réglages vers lab.apcom (1.25.0, lab ≥ 2.3.0). Remplace le modèle
// 1.24.3 qui scellait l'environnement COMPLET (trousseau compris) sous le secret du jeton WebDAV.
//
// POURQUOI : sceller sous le jeton rendait toute sauvegarde indéchiffrable dès que l'utilisateur
// changeait/régénérait son jeton — alors que la procédure de secours même lui demande d'en régénérer
// un. La clé de chiffrement et la clé d'accès étaient confondues.
//
// NOUVEAU MODÈLE (non négociable) :
//   - le backup ne contient AUCUN secret : seulement une CARTOGRAPHIE (config non secrète + l'URL
//     distante de chaque dépôt local), de quoi guider la reconstruction d'un poste neuf ;
//   - les secrets (jetons git, clés/ mots de passe WebDAV, secrets cloud) ne quittent JAMAIS la
//     machine (ils restent au trousseau local) ; on les RECONSTITUE par un assistant guidé ;
//   - le blob est scellé sous une clé de backup aléatoire (BK), rangée au trousseau local sous la
//     DEK → la cadence automatique scelle sans jamais réclamer le PIN ;
//   - la BK est déposée sur le lab ENVELOPPÉE sous (PIN ‖ poivre) : le lab ne voit que du chiffré
//     opaque, inutile sans le PIN (que le lab ne connaît jamais). Le poivre (haute entropie, par
//     membre) est servi par le lab et neutralise la faible entropie du PIN face à un vol de blobs.
//
// Récupération sur poste neuf : jeton WebDAV (atteindre le lab) → PIN de la sauvegarde (ouvrir la BK
// enveloppée) → déchiffrement de la cartographie → assistant qui fait recoller un secret neuf par
// connexion et re-cloner les dépôts depuis l'atelier.

package core

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"situlab/internal/config"
	"situlab/internal/gitx"
	"situlab/internal/keyring"
)

const (
	// bkKeyID : identifiant d'entrée du trousseau portant la clé de backup (BK), stockée en hexadécimal,
	// chiffrée sous la DEK locale comme n'importe quel secret. Jamais exportée (le backup n'a pas de
	// trousseau) ni listée dans la cartographie (ce n'est ni une instance, ni une connexion).
	bkKeyID = "labbackup/bk"

	cartoMagic   = "SITULAB-CARTO"
	cartoVersion = 1

	// pepperSep sépare le PIN du poivre dans la phrase de passe d'enveloppe (octet non imprimable,
	// absent d'un PIN comme d'un poivre base64) : lève toute ambiguïté de concaténation.
	pepperSep = "\x1f"

	labBackupKeyPath    = "/api/espace/backup/key"    // GET/PUT : BK enveloppée (octets opaques)
	labBackupPepperPath = "/api/espace/backup/pepper" // GET : poivre du membre (base64), créé à la volée
)

// RepoCarto : un dépôt local à reconstituer sur un poste neuf. NON secret (URL, branche, chemin).
type RepoCarto struct {
	Path       string `json:"path"`
	Remote     string `json:"remote,omitempty"`
	RemoteName string `json:"remote_name,omitempty"`
	Branch     string `json:"branch,omitempty"`
	HasRemote  bool   `json:"has_remote"`
}

// CartoBundle : contenu NON SECRET d'une sauvegarde lab (modèle 1.25.0).
type CartoBundle struct {
	Magic   string          `json:"magic"`
	Version int             `json:"version"`
	When    string          `json:"when"`
	Config  json.RawMessage `json:"config"`          // config complète, SANS secret (les secrets vivent au trousseau)
	Repos   []RepoCarto     `json:"repos,omitempty"` // dépôts locaux + leur distant (pour re-cloner)
}

// ReconnectItem : une connexion dont le SECRET doit être recollé après récupération (le backup ne le
// porte pas). URL/identifiant/scopes sont rappelés pour guider ; jamais de secret.
type ReconnectItem struct {
	Kind   string   `json:"kind"` // "git" | "sftp" | "cloud"
	Name   string   `json:"name"`
	URL    string   `json:"url,omitempty"`
	User   string   `json:"user,omitempty"`
	Scopes []string `json:"scopes,omitempty"`
}

// LabRecoverPlan : issue d'une récupération — la cartographie a été appliquée (config non secrète),
// il reste à recoller les secrets (Reconnect) et à re-cloner les dépôts (Repos).
type LabRecoverPlan struct {
	Conn      string          `json:"conn"`
	ID        string          `json:"id"`
	When      string          `json:"when,omitempty"`
	Reconnect []ReconnectItem `json:"reconnect"`
	Repos     []RepoCarto     `json:"repos"`
}

// wrapPass compose la phrase de passe d'enveloppe de la BK : PIN ‖ séparateur ‖ poivre.
func wrapPass(pin, pepper string) string { return pin + pepperSep + pepper }

// backupKeyHex renvoie la clé de backup (hex) du poste, en la générant au premier appel. La DEK de
// session est requise (lecture/écriture d'un secret au trousseau). L'appelant tient déjà la DEK.
func (s *Service) backupKeyHex(dek []byte) (string, error) {
	kr, err := keyring.Load()
	if err != nil {
		return "", err
	}
	if kr.Has(bkKeyID) {
		return kr.GetToken(dek, bkKeyID)
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	hexKey := hex.EncodeToString(raw)
	if err := kr.SetToken(dek, bkKeyID, "", nil, hexKey); err != nil {
		return "", err
	}
	return hexKey, nil
}

// buildCarto construit la cartographie NON SECRÈTE du poste : la config (sous-ensemble sans secret,
// toutes catégories) + l'URL distante de chaque dépôt local (lue sur disque, pour pouvoir re-cloner).
func (s *Service) buildCarto(cur *config.Config) (*CartoBundle, error) {
	subset, _ := buildConfigSubset(cur, allCats()) // keepIDs (secrets) IGNORÉS : rien ne part du trousseau
	cfgBytes, err := json.Marshal(subset)
	if err != nil {
		return nil, err
	}
	repos := make([]RepoCarto, 0, len(cur.LocalRepos))
	for _, p := range cur.LocalRepos {
		rc := RepoCarto{Path: p}
		if st, e := gitx.StatusOf(p); e == nil {
			rc.Branch = st.Branch
			rc.Remote = st.Remote
			rc.RemoteName = st.RemoteName
			rc.HasRemote = strings.TrimSpace(st.Remote) != ""
		}
		repos = append(repos, rc)
	}
	return &CartoBundle{
		Magic:   cartoMagic,
		Version: cartoVersion,
		When:    time.Now().UTC().Format(time.RFC3339),
		Config:  cfgBytes,
		Repos:   repos,
	}, nil
}

// sealCarto scelle la cartographie sous la BK (hex) — AES-256-GCM via l'enveloppe opaque auditée.
func sealCarto(bkHex string, cb *CartoBundle) ([]byte, error) {
	raw, err := json.Marshal(cb)
	if err != nil {
		return nil, err
	}
	return keyring.SealBlob(bkHex, raw)
}

// openCarto ouvre une cartographie scellée sous la BK (hex).
func openCarto(bkHex string, data []byte) (*CartoBundle, error) {
	raw, err := keyring.OpenBlob(bkHex, data)
	if err != nil {
		return nil, err
	}
	var cb CartoBundle
	if err := json.Unmarshal(raw, &cb); err != nil {
		return nil, keyring.ErrFormat
	}
	if cb.Magic != cartoMagic {
		return nil, errors.New("sauvegarde illisible : format de cartographie inattendu")
	}
	return &cb, nil
}

// --- client lab : poivre + BK enveloppée --------------------------------------------------------

// labGetPepper récupère (ou fait créer) le poivre du membre. Erreur « non pris en charge » si le lab
// n'expose pas encore l'endpoint (< 2.3.0).
func labGetPepper(base, user, pass string) (string, error) {
	status, _, data, err := labfileDo(http.MethodGet, base, user, pass, labBackupPepperPath, nil, nil)
	if err != nil {
		return "", err
	}
	if status == http.StatusNotFound {
		return "", errLabKeyUnsupported
	}
	if status < 200 || status >= 300 {
		return "", labfileHTTPError(status, data)
	}
	var r struct {
		Pepper string `json:"pepper"`
	}
	if json.Unmarshal(data, &r) != nil || strings.TrimSpace(r.Pepper) == "" {
		return "", errors.New("poivre de sauvegarde illisible renvoyé par le lab")
	}
	return r.Pepper, nil
}

// labPutWrappedKey dépose la BK enveloppée (octets opaques). Le lab ne l'inspecte jamais.
func labPutWrappedKey(base, user, pass string, wrapped []byte) error {
	status, _, data, err := labfileDo(http.MethodPut, base, user, pass, labBackupKeyPath, wrapped, map[string]string{"Content-Type": "application/octet-stream"})
	if err != nil {
		return err
	}
	if status == http.StatusNotFound {
		return errLabKeyUnsupported
	}
	if status < 200 || status >= 300 {
		return labfileHTTPError(status, data)
	}
	return nil
}

// labGetWrappedKey récupère la BK enveloppée. nil,nil si aucune n'est déposée (404 de l'objet-clé).
func labGetWrappedKey(base, user, pass string) ([]byte, error) {
	status, _, data, err := labfileDo(http.MethodGet, base, user, pass, labBackupKeyPath, nil, nil)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, nil // endpoint présent mais aucune clé encore déposée, OU endpoint absent : l'appelant tranche
	}
	if status < 200 || status >= 300 {
		return nil, labfileHTTPError(status, data)
	}
	return data, nil
}

var errLabKeyUnsupported = errors.New("ce lab ne prend pas encore en charge la récupération par PIN (endpoints /pepper et /key requis — lab ≥ 2.3.0)")

// --- dépôt de la BK enveloppée (nécessite le PIN) -----------------------------------------------

// uploadWrappedBackupKey (re)dépose sur le lab la BK enveloppée sous (pin ‖ poivre). Nécessite une
// session déverrouillée. Marque SettingsBackup.KeyUp=true au succès. best-effort chez l'appelant.
func (s *Service) uploadWrappedBackupKey(pin string) error {
	cur, err := config.Load()
	if err != nil {
		return err
	}
	if cur.SettingsBackup == nil || !cur.SettingsBackup.Enabled || strings.TrimSpace(cur.SettingsBackup.Conn) == "" {
		return nil
	}
	dek, err := s.sessionDEK()
	if err != nil {
		return err
	}
	defer zero(dek)
	bkHex, err := s.backupKeyHex(dek)
	if err != nil {
		return err
	}
	_, base, user, pass, err := s.labdataConnBase(cur.SettingsBackup.Conn)
	if err != nil {
		return err
	}
	pepper, err := labGetPepper(base, user, pass)
	if err != nil {
		return err
	}
	wrapped, err := keyring.SealBlob(wrapPass(pin, pepper), []byte(bkHex))
	if err != nil {
		return err
	}
	if err := labPutWrappedKey(base, user, pass, wrapped); err != nil {
		return err
	}
	s.ioMu.Lock()
	if c2, e := config.Load(); e == nil && c2.SettingsBackup != nil {
		c2.SettingsBackup.KeyUp = true
		if c2.Save() == nil {
			s.publish(c2)
		}
	}
	s.ioMu.Unlock()
	return nil
}

// markWrappedKeyStale remet KeyUp à false (la BK enveloppée ne correspond plus au PIN courant).
func (s *Service) markWrappedKeyStale() {
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	if c, e := config.Load(); e == nil && c.SettingsBackup != nil && c.SettingsBackup.KeyUp {
		c.SettingsBackup.KeyUp = false
		if c.Save() == nil {
			s.publish(c)
		}
	}
}

// maybeUploadWrappedKey dépose la BK enveloppée en arrière-plan quand on tient le PIN (déverrouillage,
// changement de PIN) et que la sauvegarde lab est active. force=true : toujours (PIN changé) ;
// force=false : seulement si ce n'est pas déjà fait. best-effort : un lab injoignable ou sans les
// endpoints laisse KeyUp=false, réessayé au prochain déverrouillage.
//
// Gap connu (durcissement ultérieur) : si la sauvegarde est ACTIVÉE en pleine session sans nouveau
// déverrouillage, la BK enveloppée n'est déposée qu'au déverrouillage suivant (redémarrage / auto-
// verrouillage). Les blobs poussés entre-temps ne seraient récupérables qu'après ce dépôt.
func (s *Service) maybeUploadWrappedKey(pin string, force bool) {
	cur, err := config.Load()
	if err != nil || cur.SettingsBackup == nil || !cur.SettingsBackup.Enabled || strings.TrimSpace(cur.SettingsBackup.Conn) == "" {
		return
	}
	if !force && cur.SettingsBackup.KeyUp {
		return
	}
	pinCopy := pin
	go func() { _ = s.uploadWrappedBackupKey(pinCopy) }()
}

// --- application de la cartographie + plan de reconnexion ----------------------------------------

// applyCartoConfig applique la config NON SECRÈTE reçue (remplacement par catégorie) puis ré-ancre la
// politique sous la clé d'appareil locale. Aucun secret n'est importé (le backup n'en porte pas).
func (s *Service) applyCartoConfig(cb *CartoBundle) error {
	if len(cb.Config) == 0 {
		return nil
	}
	var imp config.Config
	if err := json.Unmarshal(cb.Config, &imp); err != nil {
		return fmt.Errorf("config de la sauvegarde illisible : %w", err)
	}
	s.ioMu.Lock()
	cur, err := config.Load()
	if err != nil {
		s.ioMu.Unlock()
		return err
	}
	applyConfigSubset(cur, &imp, allCats())
	if err := cur.Save(); err != nil {
		s.ioMu.Unlock()
		return err
	}
	s.publish(cur)
	s.ioMu.Unlock()
	s.ReanchorPolicy()
	return nil
}

// buildRecoverPlan dresse la liste des connexions à reconnecter (celles SANS secret au trousseau
// local) et des dépôts à re-cloner. La connexion WebDAV d'amorce (déjà connectée) a son secret → elle
// est naturellement exclue.
func (s *Service) buildRecoverPlan(cb *CartoBundle, conn, id string) *LabRecoverPlan {
	plan := &LabRecoverPlan{Conn: conn, ID: id, When: cb.When, Reconnect: []ReconnectItem{}, Repos: []RepoCarto{}}
	var imp config.Config
	if len(cb.Config) > 0 {
		_ = json.Unmarshal(cb.Config, &imp)
	}
	kr, _ := keyring.Load() // peut être nil : on considère alors tout comme à reconnecter
	has := func(idKey string) bool { return kr != nil && kr.Has(idKey) }
	for _, in := range imp.Instances {
		if !has(in.Name) {
			plan.Reconnect = append(plan.Reconnect, ReconnectItem{Kind: "git", Name: in.Name, URL: in.URL})
		}
	}
	for _, sc := range imp.SFTPConns {
		if !has(sftpKeyID(sc.Name)) {
			plan.Reconnect = append(plan.Reconnect, ReconnectItem{Kind: "sftp", Name: sc.Name, URL: sc.Host, User: sc.User})
		}
	}
	for _, fc := range imp.FileClouds {
		if !has("filecloud/" + fc.Name) {
			plan.Reconnect = append(plan.Reconnect, ReconnectItem{Kind: "cloud", Name: fc.Name, URL: fc.URL, User: fc.User})
		}
	}
	plan.Repos = append(plan.Repos, cb.Repos...)
	return plan
}

// RecloneRepo re-clone un dépôt depuis son distant d'atelier vers dir (jeton git résolu par hôte, après
// que l'instance a été reconnectée) puis le suit. FENÊTRE (assistant de récupération).
func (s *Service) RecloneRepo(remote, dir string) (string, error) {
	if err := s.assertWritable(); err != nil {
		return "", err
	}
	if !gitx.Available() {
		return "", ErrNoGit
	}
	remote = strings.TrimSpace(remote)
	dir = strings.TrimSpace(dir)
	if remote == "" {
		return "", errors.New("ce dépôt n'a pas de distant d'atelier — il ne peut pas être reconstitué (jamais sauvegardé)")
	}
	if dir == "" {
		return "", errors.New("dossier cible requis")
	}
	token, github, baseURL := s.gitAuthForURL(remote)
	out, err := gitx.Clone(remote, dir, token, github, baseURL)
	if err != nil {
		return "", err
	}
	_ = s.AddLocalRepo(dir)
	return out, nil
}
