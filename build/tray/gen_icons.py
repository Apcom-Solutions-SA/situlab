#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 APCOM Solutions SA
#
# Generateur des icones de la zone de notification (1.22.13).
# Reproduit le logo SituLab (build/appicon.svg : tuile bleue, "S" graphe git, 2 points dores)
# et en derive les etats du picto resident :
#   - locked    : session verrouillee  -> picto grise (desature)
#   - unlocked  : session deverrouillee -> logo allume (couleur + halo doux)
#   - spark-N   : trames de scintillement (etincelle qui pulse sur les points de commit)
#
# Sorties :
#   build/tray/win/*.ico   (Windows : multi-tailles 16/20/24/32/48)
#   build/tray/png/*.png   (macOS / Linux : 32 px)
#
# Dependance : Pillow. Lancer depuis la racine du depot :  python build/tray/gen_icons.py
# Les octets produits sont embarques par go:embed (voir tray_assets_*.go). Deterministe.

import os
import math
from PIL import Image, ImageDraw, ImageFilter, ImageChops, ImageFont

SS = 8                      # supersampling (anti-aliasing par reduction)
VB = 512                    # viewBox du SVG source
HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", ".."))

# --- Trace du "S" (cubiques du SVG, coordonnees viewBox 512) ---
S_CUBICS = [
    ((322, 182), (322, 148), (292, 136), (252, 136)),
    ((252, 136), (203, 136), (176, 163), (176, 201)),
    ((176, 201), (176, 238), (208, 252), (252, 261)),
    ((252, 261), (296, 270), (328, 284), (328, 321)),
    ((328, 321), (328, 359), (300, 384), (252, 384)),
    ((252, 384), (208, 384), (190, 371), (190, 350)),
]
S_WIDTH = 56               # stroke-width du SVG
DOTS = [(322, 182), (190, 350)]
DOT_R = 38


def bez(p0, p1, p2, p3, n=48):
    pts = []
    for i in range(n + 1):
        t = i / n
        u = 1 - t
        x = u*u*u*p0[0] + 3*u*u*t*p1[0] + 3*u*t*t*p2[0] + t*t*t*p3[0]
        y = u*u*u*p0[1] + 3*u*u*t*p1[1] + 3*u*t*t*p2[1] + t*t*t*p3[1]
        pts.append((x, y))
    return pts


def s_points():
    pts = []
    for c in S_CUBICS:
        seg = bez(*c)
        if pts:
            seg = seg[1:]
        pts.extend(seg)
    return pts


def thick_line(draw, pts, width, fill):
    """Polyligne epaisse a joints/bouts ronds (approxime stroke-linecap/join=round)."""
    r = width / 2
    for (x, y) in pts:
        draw.ellipse([x - r, y - r, x + r, y + r], fill=fill)
    for i in range(len(pts) - 1):
        draw.line([pts[i], pts[i + 1]], fill=fill, width=int(width))


def vgrad(size, top, bottom):
    """Degrade vertical RVBA."""
    w, h = size
    g = Image.new("RGB", (1, h))
    for y in range(h):
        t = y / max(1, h - 1)
        g.putpixel((0, y), tuple(int(top[i] + (bottom[i] - top[i]) * t) for i in range(3)))
    return g.resize((w, h)).convert("RGBA")


def rounded_mask(size, radius):
    m = Image.new("L", size, 0)
    d = ImageDraw.Draw(m)
    d.rounded_rectangle([0, 0, size[0] - 1, size[1] - 1], radius=radius, fill=255)
    return m


def render_base(scale):
    """Rend le logo couleur a la resolution scale*SS (sur canevas transparent)."""
    S = int(VB * scale * SS)
    k = S / VB  # facteur viewBox -> pixels
    img = Image.new("RGBA", (S, S), (0, 0, 0, 0))

    # Tuile arrondie (rect 32..480, rx 116) avec degrade bleu.
    x0, y0, x1, y1 = 32 * k, 32 * k, 480 * k, 480 * k
    tile_w, tile_h = int(x1 - x0), int(y1 - y0)
    grad = vgrad((tile_w, tile_h), (0x33, 0x5A, 0x9C), (0x2A, 0x4D, 0x85))
    mask = rounded_mask((tile_w, tile_h), int(116 * k))
    img.paste(grad, (int(x0), int(y0)), mask)

    # Le "S" blanc.
    layer = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    d = ImageDraw.Draw(layer)
    pts = [(x * k, y * k) for (x, y) in s_points()]
    thick_line(d, pts, S_WIDTH * k, (255, 255, 255, 255))
    img.alpha_composite(layer)

    # Les 2 points de commit dores (halo blanc).
    d2 = ImageDraw.Draw(img)
    for (cx, cy) in DOTS:
        cx, cy, rr = cx * k, cy * k, DOT_R * k
        d2.ellipse([cx - rr - 9*k, cy - rr - 9*k, cx + rr + 9*k, cy + rr + 9*k],
                   fill=(255, 255, 255, 255))                       # anneau blanc
        d2.ellipse([cx - rr, cy - rr, cx + rr, cy + rr], fill=(0xEB, 0xB4, 0x3C, 255))
    return img, k


def add_glow(img):
    """Halo doux (logo allume) : lueur doree/blanche derriere le mark."""
    glow = img.filter(ImageFilter.GaussianBlur(radius=img.size[0] * 0.03))
    enh = Image.new("RGBA", img.size, (0, 0, 0, 0))
    enh = Image.alpha_composite(enh, glow)
    out = Image.alpha_composite(enh, img)
    return out


def add_spark(img, k, phase):
    """Etincelle a 4 branches qui pulse sur un point de commit (scintillement)."""
    out = img.copy()
    d = ImageDraw.Draw(out)
    # pulse 0..1..0 selon la trame
    p = math.sin(phase * math.pi)          # 0 -> 1 -> 0
    if p <= 0.02:
        return out
    cx, cy = DOTS[0][0] * k, DOTS[0][1] * k  # point haut-droit
    L = (34 + 26 * p) * k                     # longueur des branches
    w = max(1, int(6 * k * (0.5 + p)))
    a = int(235 * p)
    col = (255, 255, 255, a)
    d.line([(cx - L, cy), (cx + L, cy)], fill=col, width=w)
    d.line([(cx, cy - L), (cx, cy + L)], fill=col, width=w)
    dl = L * 0.5
    d.line([(cx - dl, cy - dl), (cx + dl, cy + dl)], fill=(255, 255, 255, int(a*0.6)), width=max(1, w//2))
    d.line([(cx - dl, cy + dl), (cx + dl, cy - dl)], fill=(255, 255, 255, int(a*0.6)), width=max(1, w//2))
    core = 10 * k * (0.6 + p)
    d.ellipse([cx - core, cy - core, cx + core, cy + core], fill=(255, 255, 255, a))
    return out


def _badge_font(px):
    """Police grasse pour le chiffre du badge (repli sur plusieurs familles usuelles, puis bitmap)."""
    for name in ("arialbd.ttf", "Arial Bold.ttf", "DejaVuSans-Bold.ttf", "arial.ttf", "DejaVuSans.ttf"):
        try:
            return ImageFont.truetype(name, int(px))
        except Exception:
            continue
    return ImageFont.load_default()


def add_badge(img, k, text):
    """Pastille d'alerte « retours nouveaux » (1.22.16) : bulle ambre en haut a droite portant le nombre.
    Derivee du logo allume. Le nombre est lisible des les tailles moyennes ; a 16 px la bulle coloree
    suffit a signaler la charge (le compte exact vit aussi dans l'infobulle et la mini-vue)."""
    out = img.copy()
    S = out.size[0]
    d = ImageDraw.Draw(out)
    r = S * 0.30                      # rayon de la bulle (~30% du cote)
    cx = S - r - S * 0.045
    cy = r + S * 0.045
    ring = S * 0.03                   # anneau sombre : contraste sur fonds clairs de la barre
    d.ellipse([cx - r - ring, cy - r - ring, cx + r + ring, cy + r + ring], fill=(18, 22, 31, 255))
    d.ellipse([cx - r, cy - r, cx + r, cy + r], fill=(0xF4, 0xB4, 0x30, 255))
    # Chiffre blanc centre dans la bulle.
    font = _badge_font(r * (1.25 if len(text) == 1 else 0.95))
    try:
        bbox = d.textbbox((0, 0), text, font=font)
        tw, th = bbox[2] - bbox[0], bbox[3] - bbox[1]
        d.text((cx - tw / 2 - bbox[0], cy - th / 2 - bbox[1]), text, font=font, fill=(255, 255, 255, 255))
    except Exception:
        pass
    return out


def desaturate(img):
    """Picto grise (verrouille) : desature + leger assombrissement, alpha conserve."""
    r, g, b, a = img.split()
    gray = ImageChops.add(ImageChops.add(r.point(lambda v: v*0.3), g.point(lambda v: v*0.59)),
                          b.point(lambda v: v*0.11))
    gray = gray.point(lambda v: int(40 + v * 0.72))   # relever le noir, baisser le contraste
    out = Image.merge("RGBA", (gray, gray, gray, a))
    return out


def finalize(big, size):
    return big.resize((size, size), Image.LANCZOS)


def main():
    win_dir = os.path.join(ROOT, "build", "tray", "win")
    png_dir = os.path.join(ROOT, "build", "tray", "png")
    os.makedirs(win_dir, exist_ok=True)
    os.makedirs(png_dir, exist_ok=True)

    base, k = render_base(1.0)                 # haute resolution (512*SS)
    unlocked = add_glow(base)
    locked = desaturate(base)

    SPARK_FRAMES = 6
    variants = {"locked": locked, "unlocked": unlocked}
    for i in range(SPARK_FRAMES):
        variants[f"spark-{i}"] = add_spark(unlocked, k, i / (SPARK_FRAMES - 1))

    # Badges « retours nouveaux » (1.22.16) : 1..9 puis 9+ (au-dela), derives du logo allume.
    for n in range(1, 10):
        variants[f"badge-{n}"] = add_badge(unlocked, k, str(n))
    variants["badge-9plus"] = add_badge(unlocked, k, "9+")

    ico_sizes = [16, 20, 24, 32, 48]
    for name, bigimg in variants.items():
        # ICO multi-tailles (Windows)
        frames = [finalize(bigimg, s) for s in ico_sizes]
        frames[0].save(os.path.join(win_dir, name + ".ico"),
                       sizes=[(s, s) for s in ico_sizes],
                       append_images=frames[1:])
        # PNG 32 px (macOS / Linux)
        finalize(bigimg, 32).save(os.path.join(png_dir, name + ".png"))
        print("ecrit", name)

    print("OK ->", win_dir, "et", png_dir)


if __name__ == "__main__":
    main()
