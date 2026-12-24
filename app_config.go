// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package main

import (
	"os"
	"situlab/internal/config"
	"situlab/internal/core"

	wailsrt "github.com/wailsapp/wails/v2/pkg/runtime"
)

func (a *App) ExportConfig(exportPIN string, categories []string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	return a.svc.ExportConfig(exportPIN, categories)
}

// --- Sauvegarde CHIFFRÉE des réglages vers lab.apcom (1.24.3) ---
// Opération CŒUR ↔ lab, INVISIBLE à l'agent : bindings FENÊTRE uniquement (aucun Op démon / CLI / MCP).
// 1.25.0 : le blob est une CARTOGRAPHIE SANS SECRET, scellée sous une clé de backup (BK) rangée au
// trousseau local et déposée sur le lab enveloppée par le PIN+poivre ; lab ne voit que du chiffré.

// SettingsBackupCfg renvoie le réglage courant (activé, connexion WebDAV, dernière sauvegarde).
func (a *App) SettingsBackupCfg() config.SettingsBackupCfg {
	if err := a.ready(); err != nil {
		return config.SettingsBackupCfg{}
	}
	return a.svc.SettingsBackupCfg()
}

// SetSettingsBackup active/désactive la sauvegarde des réglages vers lab + fixe la connexion WebDAV.
func (a *App) SetSettingsBackup(conn string, enabled bool) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.svc.SetSettingsBackup(conn, enabled)
}

// LabBackupPushNow pousse MAINTENANT une sauvegarde chiffrée (geste manuel). name vide = horodaté ; conn
// vide = connexion configurée. force=true ignore le « rien n'a changé ».
func (a *App) LabBackupPushNow(conn, name string, force bool) (*core.LabBackupPushResult, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.LabBackupPush(conn, name, force)
}

// LabBackupList liste les sauvegardes du membre sur lab (métadonnées seules).
func (a *App) LabBackupList(conn string) (*core.LabBackupIndex, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.LabBackupList(conn)
}

// LabBackupRestore télécharge + déchiffre (cœur, clé = BK dérivée du PIN source + poivre lab) + applique
// la cartographie NON SECRÈTE, et renvoie le PLAN de reconstruction (connexions à recoller, dépôts à
// re-cloner). sourcePIN = le PIN qu'avait le SituLab au moment de la sauvegarde (1.25.0).
func (a *App) LabBackupRestore(conn, id, sourcePIN string) (*core.LabRecoverPlan, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.LabBackupRestore(conn, id, sourcePIN)
}

// RecloneRepo re-clone un dépôt depuis son distant d'atelier vers dir (assistant de récupération 1.25.0).
// À appeler APRÈS avoir reconnecté l'instance git (le jeton est résolu par hôte).
func (a *App) RecloneRepo(remote, dir string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	return a.svc.RecloneRepo(remote, dir)
}

func (a *App) ListConfigBackups() []core.ConfigBackupInfo {
	if err := a.ready(); err != nil {
		return nil
	}
	return a.svc.ListConfigBackups()
}

func (a *App) DeleteConfigBackup(name string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.svc.DeleteConfigBackup(name)
}

func (a *App) ImportConfigFile(importPIN, name string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.svc.ImportConfigFile(importPIN, name)
}

func (a *App) InspectConfigBackup(name string) (map[string]any, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.InspectConfigBackup(name)
}

// SaveConfigBackupAs copie une sauvegarde vers un emplacement choisi (pour l'emporter sur une autre machine).
func (a *App) SaveConfigBackupAs(name string) error {
	if err := a.ready(); err != nil {
		return err
	}
	data, err := a.svc.ReadConfigBackup(name)
	if err != nil {
		return err
	}
	dest, err := wailsrt.SaveFileDialog(a.ctx, wailsrt.SaveDialogOptions{DefaultFilename: name, Title: "Enregistrer la sauvegarde SituLab"})
	if err != nil {
		return err
	}
	if dest == "" {
		return nil
	}
	return os.WriteFile(dest, data, 0o600)
}

// ImportConfigFromFile ouvre un sélecteur de fichier .slbak et l'importe sous importPIN.
func (a *App) ImportConfigFromFile(importPIN string) error {
	if err := a.ready(); err != nil {
		return err
	}
	path, err := wailsrt.OpenFileDialog(a.ctx, wailsrt.OpenDialogOptions{Title: "Choisir une sauvegarde SituLab (.slbak)", Filters: []wailsrt.FileFilter{{DisplayName: "Sauvegarde SituLab (*.slbak)", Pattern: "*.slbak"}}})
	if err != nil {
		return err
	}
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return a.svc.ImportConfig(importPIN, data)
}
