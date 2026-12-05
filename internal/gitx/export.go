// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package gitx

import (
	"archive/tar"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ExportRef extrait les fichiers SUIVIS d'un ref (branche, tag, commit) d'un dépôt vers destDir, via
// `git archive` : seuls les fichiers versionnés du ref sortent — jamais `.git`, jamais un fichier
// ignoré ni une modification non commitée. destDir doit exister. Sert à publier l'arbre d'un ref sur
// une cible de fichiers (SFTP) sans emporter la mécanique git.
func ExportRef(dir, ref, destDir string) error {
	if strings.TrimSpace(ref) == "" {
		ref = "HEAD"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "archive", "--format=tar", ref)
	hideProcess(cmd) // Windows : pas de console qui s'ouvre à la publication (même garde que gitx.go)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	exErr := extractTar(stdout, destDir)
	// On draine/attend la fin de git quoi qu'il arrive (évite un process zombie).
	waitErr := cmd.Wait()
	if exErr != nil {
		return exErr
	}
	if waitErr != nil {
		return fmt.Errorf("git archive %s a échoué : %w", ref, waitErr)
	}
	return nil
}

// extractTar déballe un flux tar sous destDir, en refusant tout chemin qui s'échappe de destDir
// (défense « tar slip »). Ne crée que des dossiers et des fichiers réguliers.
func extractTar(r io.Reader, destDir string) error {
	root, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		clean := filepath.Clean(hdr.Name)
		if clean == "." {
			continue
		}
		target := filepath.Join(root, clean)
		// Anti-échappement : la cible doit rester STRICTEMENT sous root.
		rel, err := filepath.Rel(root, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("entrée d'archive hors du dossier cible : %q", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, tr); err != nil { //nolint:gosec // taille bornée par le dépôt git local de l'utilisateur
				_ = f.Close()
				return err
			}
			if err := f.Close(); err != nil {
				return err
			}
		default:
			// liens symboliques et autres types ignorés : une maquette HTML n'en a pas besoin, et on
			// évite ainsi toute surprise de lien hors arbre.
		}
	}
}
