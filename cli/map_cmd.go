// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package cli

import (
	"fmt"
	"sort"
	"strings"

	"situlab/internal/core"

	"github.com/spf13/cobra"
)

// cmdMap : la CARTE des dépôts pour l'IA — la couche de classement propre à SituLab. En un appel,
// l'IA voit chaque dépôt appairé avec : son rôle (KERNEL / spoke / normal), son tag projet, le lien
// local↔atelier↔vitrine, et le fichier d'ouverture (run) du KERNEL/spoke. C'est l'entrée pour qu'un
// agent comprenne l'organisation d'un poste sans deviner. Lecture seule, hors ligne (config + git local).
func cmdMap() *cobra.Command {
	return &cobra.Command{
		Use:   "map",
		Short: "Carte des dépôts pour l'IA (KERNEL/spoke/tag + liens local↔atelier↔vitrine)",
		Long: "Donne, pour chaque dépôt appairé : son rôle (KERNEL/spoke/normal), son tag de classement,\n" +
			"le clone LOCAL sur ce poste, le dépôt ATELIER (source de vérité), le nombre de VITRINES\n" +
			"(production), et le fichier d'ouverture (run) s'il est défini.\n\n" +
			"Rappel du modèle SituLab : l'`origin` du clone local est l'ATELIER (lien exact). Une VITRINE est\n" +
			"un dépôt de PRODUCTION séparé, relié par PROMOTION (version/tag), pas par un remote git.\n" +
			"Pour « ouvrir » un KERNEL, lire le fichier donné par `situlab kernel open`.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rows, err := svc.ProjectsLight()
			if err != nil {
				return err
			}
			// Enrichit la carte des PUBLICATIONS WebDAV (dépôt git → dossier en ligne) : l'agent voit, au
			// « dire bonjour », non seulement local↔atelier↔vitrine et CORPUS, mais aussi OÙ chaque projet
			// est réellement publié. Best-effort : sans WebDAV joignable, la carte reste nue (jamais d'échec).
			if links, lerr := svc.SFTPGitLinks(); lerr == nil {
				core.AttachWebDAVPublications(rows, links)
			}
			// Tri : KERNEL d'abord, puis spokes, puis par tag, puis par nom.
			sort.SliceStable(rows, func(i, j int) bool {
				ri := roleRank(rows[i].Kernel, rows[i].Spoke)
				rj := roleRank(rows[j].Kernel, rows[j].Spoke)
				if ri != rj {
					return ri < rj
				}
				if rows[i].Tag != rows[j].Tag {
					return strings.ToLower(rows[i].Tag) < strings.ToLower(rows[j].Tag)
				}
				return strings.ToLower(rows[i].Name) < strings.ToLower(rows[j].Name)
			})
			return emit(cmd, rows, func() {
				if len(rows) == 0 {
					fmt.Fprintln(cmd.OutOrStdout(), "Aucun dépôt appairé. L'humain appaire ses dépôts dans la fenêtre (Dépôts git).")
					return
				}
				for _, p := range rows {
					role := "dépôt"
					if p.Kernel {
						role = "KERNEL"
					} else if p.Spoke {
						role = "spoke"
					}
					tag := strings.Join(p.Tags, ", ")
					if tag == "" {
						tag = "—"
					}
					local := "non cloné ici"
					if p.Local != nil && p.Local.Path != "" {
						local = p.Local.Path
					}
					run := ""
					if p.KernelRun != "" {
						run = "  ouverture=" + p.KernelRun
					} else if p.SpokeRun != "" {
						run = "  run=" + p.SpokeRun
					}
					fmt.Fprintf(cmd.OutOrStdout(), "[%s] %s  (tag: %s)%s\n", role, p.Name, tag, run)
					fmt.Fprintf(cmd.OutOrStdout(), "    atelier : %s/%s @ %s\n", p.Atelier.Owner, p.Atelier.Repo, p.Atelier.Instance)
					fmt.Fprintf(cmd.OutOrStdout(), "    local   : %s\n", local)
					fmt.Fprintf(cmd.OutOrStdout(), "    vitrines: %d (production ; reliées par promotion)\n", p.Vitrines)
					if len(p.WebOrigins) > 0 { // relie une page ouverte dans le navigateur à ce projet (1.26)
						fmt.Fprintf(cmd.OutOrStdout(), "    web     : %s\n", strings.Join(p.WebOrigins, ", "))
					}
					// Interrelations dépôt ↔ spoke ↔ KERNEL (1.24.2), brutes et dans les deux sens.
					if p.Kernel && len(p.Spokes) > 0 {
						fmt.Fprintf(cmd.OutOrStdout(), "    spokes  : %s\n", strings.Join(p.Spokes, ", "))
					}
					if p.Spoke {
						if p.SpokeKernel != "" {
							fmt.Fprintf(cmd.OutOrStdout(), "    kernel  : %s\n", p.SpokeKernel)
						}
						if len(p.ReferencedBy) > 0 {
							fmt.Fprintf(cmd.OutOrStdout(), "    réf-par : %s  (dépôts dont ce spoke est le spoke référent)\n", strings.Join(p.ReferencedBy, ", "))
						}
					}
					// Publications WebDAV (v1.22.10) : où l'arbre de l'atelier est déposé en ligne, et quand.
					for _, w := range p.WebDAV {
						dir := w.Dir
						if dir == "" {
							dir = "(racine)"
						}
						when := "jamais publié depuis ce poste"
						if w.Published {
							when = "publié"
							if w.LastGitSync != "" {
								when += " le " + w.LastGitSync
							}
						}
						fmt.Fprintf(cmd.OutOrStdout(), "    webdav  : %s → %s  (%s)\n", w.Conn, dir, when)
					}
					// Diffusion vers un domaine propre (1.22.21) : capacité agent. La maquette publiée sur lab
					// peut être diffusée par SFTP vers un domaine externe — l'agent peut en voir l'état et la
					// déclencher. Indice une fois par projet publié (le détail/slug vient de `sftp diffusion`).
					if len(p.WebDAV) > 0 {
						fmt.Fprintln(cmd.OutOrStdout(), "    diffusion: domaine propre possible — `situlab sftp diffusion show <slug>` (état/journal), `sftp diffusion publish <slug>` (publier : miroir SFTP, dépose+élague)")
					}
					// Spoke référent (1.22.16) : maillon « dépôt git → spoke » de la chaîne de contexte des
					// retours. Pour traiter les retours des maquettes de ce dépôt, ouvre d'abord ce spoke.
					if p.SpokeRef != "" {
						chain := p.SpokeRef
						if p.SpokeRefKernel != "" {
							chain += " → KERNEL " + p.SpokeRefKernel
						}
						fmt.Fprintf(cmd.OutOrStdout(), "    spoke-réf: %s  (ouvre-le pour traiter les retours des maquettes de ce dépôt ; voir `situlab retours chain`)\n", chain)
					}
					// Correspondance CORPUS↔dépôt (v1.18.2) : fichiers/dossiers cloud reliés à ce projet,
					// filtrés par le périmètre autorisé. [IA:actif/partiel/inactif] = cet agent voit-il ce chemin.
					for _, c := range p.Corpus {
						parts := make([]string, 0, len(c.Paths))
						for _, pp := range c.Paths {
							parts = append(parts, fmt.Sprintf("%s [IA:%s]", pp.Path, pp.AI))
						}
						if len(parts) > 0 {
							fmt.Fprintf(cmd.OutOrStdout(), "    corpus  : %s → %s\n", c.Cloud, strings.Join(parts, ", "))
						}
					}
				}
			})
		},
	}
}

// roleRank ordonne les rôles : KERNEL (0), spoke (1), dépôt normal (2).
func roleRank(kernel, spoke bool) int {
	switch {
	case kernel:
		return 0
	case spoke:
		return 1
	default:
		return 2
	}
}
