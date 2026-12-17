// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package main

import (
	"errors"
	"os"

	"situlab/internal/config"
	"situlab/internal/core"
	"situlab/internal/sftp"

	wailsrt "github.com/wailsapp/wails/v2/pkg/runtime"
)

// --- Dépôts SFTP (v1.22) — surface fenêtre -------------------------------------------------
// Le réglage des connexions vit dans Réglages ▸ onglet SFTP (comme git et cloud). Parcourir = lecture ;
// déposer = écriture → PIN (publication en ligne). La fenêtre peut prévisualiser (SFTPPlan) avant le PIN.

// SFTPConns liste les dépôts SFTP configurés (aucun secret).
func (a *App) SFTPConns() ([]config.SFTPConn, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.SFTPConns(), nil
}

// AddSFTP connecte un serveur SFTP (teste + mémorise la clé d'hôte).
func (a *App) AddSFTP(name, host string, port int, user, auth, rootDir, secret, passphrase string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.svc.AddSFTP(name, host, port, user, auth, rootDir, secret, passphrase)
}

// EditSFTP modifie une connexion SFTP existante (teste + re-mémorise la clé d'hôte). Secret/phrase
// vides = on garde les actuels. FENÊTRE uniquement, comme EditFileCloud.
func (a *App) EditSFTP(name, host string, port int, user, auth, rootDir, newSecret, newPassphrase string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.svc.EditSFTP(name, host, port, user, auth, rootDir, newSecret, newPassphrase)
}

func (a *App) RemoveSFTP(name string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.svc.RemoveSFTP(name)
}

func (a *App) SetDefaultSFTP(name string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.svc.SetDefaultSFTP(name)
}

// SFTPHealth teste chaque connexion SFTP (pastille de santé en fenêtre). FENÊTRE uniquement.
func (a *App) SFTPHealth() ([]core.SFTPHealthItem, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.SFTPHealth()
}

// SFTPList parcourt un dossier distant (taille + date par entrée).
func (a *App) SFTPList(conn, dir string) ([]sftp.Entry, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.SFTPList(conn, dir)
}

// SFTPPlan simule un dépôt (créés/écrasés/ignorés, avec les dates) — pour la prévisualisation avant PIN.
func (a *App) SFTPPlan(conn, remoteDir, srcKind, srcPath, srcRef, onExist string) (*core.SFTPDepositReport, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.SFTPPlan(conn, remoteDir, core.SFTPSource{Kind: srcKind, Path: srcPath, Ref: srcRef}, onExist)
}

// SFTPDeposit dépose réellement les fichiers (PIN requis).
func (a *App) SFTPDeposit(conn, remoteDir, srcKind, srcPath, srcRef, onExist, pin string) (*core.SFTPDepositReport, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	rep, err := a.svc.SFTPDeposit(conn, remoteDir, core.SFTPSource{Kind: srcKind, Path: srcPath, Ref: srcRef}, onExist, pin)
	if err == nil {
		a.afterWrite()
	}
	return rep, err
}

// SFTPDelete supprime un fichier ou dossier distant (PIN requis). Geste de fenêtre EXPLICITE et
// destructif, distinct du dépôt additif. Non exposé à la CLI/MCP (un agent ne supprime pas en ligne).
func (a *App) SFTPDelete(conn, relPath, pin string) error {
	if err := a.ready(); err != nil {
		return err
	}
	err := a.svc.SFTPDelete(conn, relPath, pin)
	if err == nil {
		a.afterWrite()
	}
	return err
}

// SetSFTPGitLink lie (ou délie, gitURL vide) un dépôt git à une connexion SFTP — « mise à jour en 1 clic
// depuis git ». Un dépôt privé hébergé sur une instance connue est publiable via son jeton. FENÊTRE.
func (a *App) SetSFTPGitLink(name, gitURL, gitRef string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.svc.SetSFTPGitLink(name, gitURL, gitRef)
}

// SFTPPlanFromGit simule la mise à jour d'une connexion depuis son dépôt git lié (prévisualisation).
func (a *App) SFTPPlanFromGit(conn, remoteDir, onExist string) (*core.SFTPDepositReport, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.SFTPPlanFromGit(conn, remoteDir, onExist)
}

// SFTPUpdateFromGit dépose l'arbre du dépôt git lié (sa branche) vers la connexion (PIN requis).
func (a *App) SFTPUpdateFromGit(conn, remoteDir, onExist, pin string) (*core.SFTPDepositReport, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	rep, err := a.svc.SFTPUpdateFromGit(conn, remoteDir, onExist, pin)
	if err == nil {
		a.afterWrite()
	}
	return rep, err
}

// SetSFTPPINPolicy règle, par connexion WebDAV, l'exigence de PIN par CLASSE d'action (lecture /
// publication / réorganisation / suppression). Niveaux : "none" (sans PIN, autonome), "pin" (PIN requis),
// "forbid" (interdit à l'agent), "" (défaut). FENÊTRE UNIQUEMENT : l'humain décide ce qui exige un PIN.
// Re-signe la politique de sécurité.
func (a *App) SetSFTPPINPolicy(name, readLevel, writeLevel, moveLevel, deleteLevel string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.svc.SetSFTPPINPolicy(name,
		config.SFTPOpLevel(readLevel), config.SFTPOpLevel(writeLevel),
		config.SFTPOpLevel(moveLevel), config.SFTPOpLevel(deleteLevel))
}

// SFTPPlanVersion simule la publication d'une version de maquette (résout la réf, calcule le <ref> et le
// chemin, simule le dépôt — rien n'est écrit, aucun enregistrement). Prévisualisation.
func (a *App) SFTPPlanVersion(conn, slug, ref string) (*core.SFTPVersionResult, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.SFTPPlanVersion(conn, slug, ref)
}

// SFTPPublishVersion dépose l'arborescence d'une version dans .versions/<ref>/ puis l'enregistre auprès
// de lab (écriture → politique PIN de la connexion). FENÊTRE.
func (a *App) SFTPPublishVersion(conn, slug, ref, pin string) (*core.SFTPVersionResult, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	res, err := a.svc.SFTPPublishVersion(conn, slug, ref, pin)
	if err == nil {
		a.afterWrite()
	}
	return res, err
}

// SFTPVersions interroge lab pour l'index des versions d'un projet (réconciliation). Lecture seule.
func (a *App) SFTPVersions(conn, slug string) (*core.SFTPVersionIndex, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.SFTPVersions(conn, slug)
}

// SFTPDiffusionDigest renvoie le digest des diffusions (projets poussés vers un domaine externe) d'une
// connexion. Lecture seule. FENÊTRE. (contrat lab.apcom 1.2.1, 1.22.19)
func (a *App) SFTPDiffusionDigest(conn string) (*core.SFTPDiffusionDigest, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.SFTPDiffusionDigest(conn)
}

// SFTPDiffusionProject renvoie la config détaillée + journal de diffusion d'un projet. Lecture seule. FENÊTRE.
func (a *App) SFTPDiffusionProject(conn, slug string) (*core.SFTPDiffusion, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.SFTPDiffusionProject(conn, slug)
}

// SFTPSetDiffusion enregistre/met à jour l'accès SFTP de diffusion d'un projet vers un domaine externe (le
// secret, s'il est fourni, est scellé côté lab). Écriture → politique PIN de la connexion. FENÊTRE.
func (a *App) SFTPSetDiffusion(conn, slug, domain, host string, port int, user, auth, secret, passphrase, remotePath, pin string) (*core.SFTPDiffusion, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	cfg := core.SFTPDiffusionConfig{
		Domain: domain, Host: host, Port: port, User: user, Auth: auth,
		Secret: secret, Passphrase: passphrase, RemotePath: remotePath,
	}
	res, err := a.svc.SFTPSetDiffusion(conn, slug, cfg, pin)
	if err == nil {
		a.afterWrite()
	}
	return res, err
}

// SFTPPublishDiffusion déclenche la publication de la maquette vers le domaine (lab exécute l'envoi SFTP,
// synchrone). Écriture → politique PIN de la connexion. FENÊTRE. (contrat lab.apcom 1.2.3, 1.22.21)
func (a *App) SFTPPublishDiffusion(conn, slug, ref, by, pin string) (*core.DiffusionPublishResult, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	res, err := a.svc.SFTPPublishDiffusion(conn, slug, ref, by, pin)
	if err == nil {
		a.afterWrite()
	}
	return res, err
}

// SFTPGitMapping renvoie, pour une connexion de dépôt, la liste des dossiers accessibles et leur dépôt
// git lié (source de vérité = le serveur, ex. lab.apcom ; croisé avec les instances git connues). Lecture
// seule : alimente l'affichage « par dossier » et la mise à jour git par dossier. FENÊTRE.
func (a *App) SFTPGitMapping(conn string) (*core.SFTPMapping, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.SFTPGitMapping(conn)
}

// SFTPGitLinks renvoie l'index INVERSE « dépôt git → dossier WebDAV où il est publié », agrégé sur toutes
// les connexions (v1.22.10). Alimente le badge « publié en ligne » de la page Dépôts git et l'ouverture
// croisée git ↔ WebDAV. Lecture seule, best-effort. FENÊTRE.
func (a *App) SFTPGitLinks() ([]core.SFTPGitLink, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.SFTPGitLinks()
}

// SFTPPickFolder ouvre le sélecteur de dossier natif (source « fichiers » d'un dépôt). Renvoie le
// chemin choisi (vide si annulé).
func (a *App) SFTPPickFolder() (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	if a.ctx == nil {
		return "", nil
	}
	return wailsrt.OpenDirectoryDialog(a.ctx, wailsrt.OpenDialogOptions{Title: "Dossier à déposer (maquette)"})
}

// SFTPPickKeyFile ouvre le sélecteur de fichier pour choisir une clé privée SSH (ajout d'une connexion
// par clé). Renvoie le chemin choisi (vide si annulé).
func (a *App) SFTPPickKeyFile() (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	if a.ctx == nil {
		return "", nil
	}
	return wailsrt.OpenFileDialog(a.ctx, wailsrt.OpenDialogOptions{Title: "Clé privée SSH"})
}

// SFTPReadKeyFile lit le CONTENU d'un fichier de clé privée que l'humain vient de choisir en fenêtre
// (pour AddSFTP, auth=key). Le contenu n'est utilisé que le temps de la connexion, puis chiffré au
// trousseau par le cœur — il n'est jamais conservé côté interface. Plafonné (une clé SSH est petite).
func (a *App) SFTPReadKeyFile(path string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if fi.Size() > 1<<20 { // 1 Mio : une clé privée SSH est bien plus petite
		return "", errSFTPKeyTooBig
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

var errSFTPKeyTooBig = errors.New("fichier de clé trop volumineux (une clé privée SSH fait quelques Ko)")
