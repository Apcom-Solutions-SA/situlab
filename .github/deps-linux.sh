#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 APCOM Solutions SA
#
# Bibliothèques de la fenêtre (GTK3, WebKit2GTK) pour les travaux Linux de la CI.
# Vécu le 2026-12-29 (v1.26.0) : apt-get bloqué plus de dix minutes sur le téléchargement. Chaque essai est
# donc borné ; après un échec, on quitte le miroir d'Azure pour celui d'Ubuntu.
set -euo pipefail

packages=(libgtk-3-dev libwebkit2gtk-4.1-dev)
opts=(-o Acquire::Retries=2 -o Acquire::http::Timeout=20 -o Acquire::https::Timeout=20 -o DPkg::Lock::Timeout=60)

for try in 1 2 3; do
  if sudo timeout -k 10 90 apt-get "${opts[@]}" update &&
    sudo timeout -k 10 180 apt-get "${opts[@]}" install -y --download-only "${packages[@]}"; then
    # Tout est sur le disque : l'installation ne dépend plus du réseau.
    exec sudo DEBIAN_FRONTEND=noninteractive apt-get "${opts[@]}" install -y --no-download "${packages[@]}"
  fi
  echo "::warning::Paquets Ubuntu : essai $try sans succès"
  for f in /etc/apt/apt-mirrors.txt /etc/apt/sources.list; do
    if [ -f "$f" ]; then sudo sed -i 's|azure\.archive\.ubuntu\.com|archive.ubuntu.com|g' "$f"; fi
  done
  sleep $((try * 5))
done
echo "::error::Paquets Ubuntu indisponibles après trois essais : relancer le travail plus tard."
exit 1
