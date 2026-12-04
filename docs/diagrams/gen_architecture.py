#!/usr/bin/env python3
"""Generate docs/diagrams/architecture.svg and request-flow.svg (stdlib only).

Brand logos come from the `simple-icons` npm package (CC0). Point ICONS_DIR at
the extracted `package/icons` directory:
  mkdir /tmp/si && cd /tmp/si && npm pack simple-icons && tar xzf simple-icons-*.tgz
  ICONS_DIR=/tmp/si/package/icons python3 docs/diagrams/gen_architecture.py
Only the single <path d="..."/> of each icon is read (treated as data).
"""
import os, re, sys
from xml.sax.saxutils import escape

HERE = os.path.dirname(os.path.abspath(__file__))
ICONS_DIR = os.environ.get("ICONS_DIR") or (sys.argv[1] if len(sys.argv) > 1 else
    "/tmp/claude-1000/-home-tajwar-dev/d810ecc5-82cd-4c2d-ad4f-0a8bf0b59e76/scratchpad/icons/package/icons")
FONT = "Inter, 'Segoe UI', Helvetica, Arial, sans-serif"
INK, MUTED, LINE, BLUE = "#1F2937", "#6B7280", "#4B5563", "#1F6FEB"
_cache = {}


def icon_path(slug):
    if slug not in _cache:
        with open(os.path.join(ICONS_DIR, slug + ".svg"), encoding="utf-8") as f:
            m = re.search(r'<path d="([^"]+)"', f.read())
        _cache[slug] = m.group(1)
    return _cache[slug]


# hand-drawn glyphs on a 24x24 box (stroke style, drawn in the tile fg colour)
GLYPH = {
    "mesh": '<g fill="none" stroke="{c}" stroke-width="1.8" stroke-linecap="round"><path d="M6 7l12 0M6 7l6 11M18 7l-6 11"/><circle cx="6" cy="7" r="2.6" fill="{c}"/><circle cx="18" cy="7" r="2.6" fill="{c}"/><circle cx="12" cy="18" r="2.6" fill="{c}"/></g>',
    "replay": '<g fill="none" stroke="{c}" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M4.5 12a7.5 7.5 0 1 0 2.4-5.5"/><path d="M4 4v4h4"/><path d="M10.5 9.2l4.2 2.8-4.2 2.8z" fill="{c}"/></g>',
    "rules": '<g fill="none" stroke="{c}" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M4 7l2 2 3-3.5M4 16l2 2 3-3.5"/><path d="M12 7.5h8M12 16.5h8"/></g>',
}
TILE_RX = 14


class Svg:
    def __init__(self, w, h):
        self.w, self.h, self.out = w, h, []

    def add(self, s):
        self.out.append(s)

    def text(self, x, y, s, size=14, weight=400, fill=INK, anchor="start", halo=False, extra=""):
        st = ' stroke="#fff" stroke-width="4" paint-order="stroke" stroke-linejoin="round"' if halo else ""
        self.add(f'<text x="{x}" y="{y}" font-size="{size}" font-weight="{weight}" fill="{fill}" '
                 f'text-anchor="{anchor}"{st} {extra}>{escape(s)}</text>')

    def rect(self, x, y, w, h, fill="none", stroke=None, sw=1.2, rx=0, dash=None, extra=""):
        s = f' stroke="{stroke}" stroke-width="{sw}"' if stroke else ""
        d = f' stroke-dasharray="{dash}"' if dash else ""
        self.add(f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="{rx}" fill="{fill}"{s}{d} {extra}/>')

    def band(self, x, y, w, h, label):
        self.rect(x, y, w, h, "#FAFBFD", "#C4CAD4", 1.2, 6)
        self.add(f'<text transform="translate({x+25} {y+h-16}) rotate(-90)" font-size="15" font-weight="700" '
                 f'letter-spacing="1.2" fill="#667085">{escape(label)}</text>')

    def logo(self, cx, cy, spec, fg, size):
        s = size / 24.0
        if spec[0] == "si":
            body = f'<path d="{icon_path(spec[1])}" fill="{fg}"/>'
        else:
            body = GLYPH[spec[1]].format(c=fg)
        self.add(f'<g transform="translate({cx-size/2:.1f} {cy-size/2:.1f}) scale({s:.3f})">{body}</g>')

    def tile(self, cx, cy, title, sub, color, spec, fg="#fff", size=72, sub2=None, border=None):
        x, y = cx - size / 2, cy - size / 2
        self.rect(x + 0, y + 3, size, size, "#0000001A", None, rx=TILE_RX)  # soft shadow
        self.rect(x, y, size, size, color, border, 1.5 if border else 0, TILE_RX)
        self.logo(cx, cy, spec, fg, size * 0.52)
        ty = cy + size / 2 + 22
        self.text(cx, ty, title, 15, 700, INK, "middle")
        self.text(cx, ty + 18, sub, 12.5, 400, MUTED, "middle")
        if sub2:
            self.text(cx, ty + 34, sub2, 12.5, 400, MUTED, "middle")

    def arrow(self, pts, dashed=False, head=True, tail=False, color=LINE, sw=2):
        d = "M" + " L".join(f"{x} {y}" for x, y in pts)
        da = ' stroke-dasharray="7 5"' if dashed else ""
        me = ' marker-end="url(#ah)"' if head else ""
        ms = ' marker-start="url(#ah)"' if tail else ""
        self.add(f'<path d="{d}" fill="none" stroke="{color}" stroke-width="{sw}"{da}{me}{ms} '
                 f'stroke-linejoin="round"/>')

    def dot(self, x, y):
        self.add(f'<circle cx="{x}" cy="{y}" r="4" fill="{LINE}"/>')

    def badge(self, x, y, n):
        self.add(f'<circle cx="{x}" cy="{y}" r="13" fill="{BLUE}" stroke="#fff" stroke-width="2.5"/>')
        self.text(x, y + 5, str(n), 14, 700, "#fff", "middle")

    def label(self, x, y, s, anchor="middle", size=12.5, fill=INK, weight=500):
        self.text(x, y, s, size, weight, fill, anchor, halo=True)

    def chevron(self, x, y, w, h, s, fill, stroke, tip=14, fg=INK):
        pts = f"{x},{y} {x+w-tip},{y} {x+w},{y+h/2} {x+w-tip},{y+h} {x},{y+h} {x+tip},{y+h/2}"
        self.add(f'<polygon points="{pts}" fill="{fill}" stroke="{stroke}" stroke-width="1.4" stroke-linejoin="round"/>')
        self.text(x + w / 2 + 3, y + h / 2 + 5, s, 14, 700, fg, "middle")

    def chip(self, x, y, s, fill="#EEF2FF", stroke="#C7D2FE", fg="#312E81", size=13, h=28, weight=600):
        w = len(s) * size * 0.58 + 24
        self.rect(x, y, w, h, fill, stroke, 1.2, h / 2)
        self.text(x + w / 2, y + h / 2 + size * 0.35, s, size, weight, fg, "middle")
        return w

    def users(self, cx, cy):
        c = "#374151"
        self.add(f'<g fill="none" stroke="{c}" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round" '
                 f'transform="translate({cx-34} {cy-30})">'
                 '<circle cx="34" cy="16" r="9"/><path d="M17 50c0-10 7-17 17-17s17 7 17 17"/>'
                 '<circle cx="12" cy="24" r="6.5" opacity=".75"/><path d="M0 50c0-8 4-13 12-13" opacity=".75"/>'
                 '<circle cx="56" cy="24" r="6.5" opacity=".75"/><path d="M68 50c0-8-4-13-12-13" opacity=".75"/></g>')
        self.text(cx, cy + 50, "Users", 15, 700, INK, "middle")
        self.text(cx, cy + 68, "operator", 12.5, 400, MUTED, "middle")
        self.text(cx, cy + 84, "approver · judge", 12.5, 400, MUTED, "middle")

    def tag(self, x, y, w, h, fill, s, icons=(), size=15):
        self.rect(x, y, w, h, fill, None, 0, 4)
        ix = x + 12
        for slug in icons:
            self.add(f'<g transform="translate({ix} {y+h/2-11}) scale(.917)"><path d="{icon_path(slug)}" fill="#fff"/></g>')
            ix += 30
        self.text(ix + 2, y + h / 2 + 5.5, s, size, 700, "#fff")

    def render(self):
        defs = ('<defs><marker id="ah" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="8" markerHeight="8" '
                f'orient="auto-start-reverse"><path d="M0 0L10 5L0 10z" fill="{LINE}"/></marker></defs>')
        return (f'<svg xmlns="http://www.w3.org/2000/svg" width="{self.w}" height="{self.h}" '
                f'viewBox="0 0 {self.w} {self.h}" font-family="{FONT}">'
                f'<title>CHA-BAGAN OPS AI</title>{defs}<rect width="{self.w}" height="{self.h}" fill="#fff"/>'
                + "".join(self.out) + "</svg>\n")


# brand palette (simple-icons hex)
C = dict(go="#00ADD8", next="#111111", expo="#000020", pg="#4169E1", nginx="#009639", k3s="#FFC61C",
         k8s="#326CE5", otel="#425CC7", prom="#E6522C", graf="#F46800", gem="#8E75B2", gha="#2088FF",
         gh="#181717", docker="#2496ED", ubuntu="#E95420", android="#3DDC84", py="#3776AB", git="#F05032",
         loki="#2C7BB6", tempo="#6E56CF", slate="#334155", green="#16A34A")


def architecture():
    s = Svg(2400, 1500)
    # ---------------- GitHub CI/CD strip ----------------
    s.rect(380, 20, 2000, 175, "#FFFFFF", "#C4CAD4", 1.2, 6)
    s.tag(380, 20, 190, 30, C["gh"], "GitHub", ["github"])
    ty = 105
    gx = [520, 790, 1060, 1330, 1600]
    s.tile(gx[0], ty, "Repository", "main · PRs", C["gh"], ("si", "github"), size=64)
    s.tile(gx[1], ty, "Actions CI", "lint · test · build", C["gha"], ("si", "githubactions"), size=64)
    s.tile(gx[2], ty, "Images", "Docker · tag = commit SHA", C["docker"], ("si", "docker"), size=64)
    s.tile(gx[3], ty, "GHCR", "ghcr.io core · web", C["gh"], ("si", "github"), size=64)
    s.tile(gx[4], ty, "Deploy", "SSH + kubectl apply", C["k8s"], ("si", "kubernetes"), size=64)
    s.tile(2110, ty, "Android APK", "GitHub Release asset", C["android"], ("si", "android"), size=64)
    for a, b, t in [(0, 1, "push / merge"), (1, 2, "build"), (2, 3, "push"), (3, 4, "pull")]:
        s.arrow([(gx[a] + 40, ty), (gx[b] - 40, ty)])
        s.label((gx[a] + gx[b]) / 2, ty - 8, t)
    s.arrow([(gx[1], ty - 36), (gx[1], 52), (2110, 52), (2110, ty - 36)], dashed=True)
    s.label(1450, 46, "APK build on merge to main")
    s.arrow([(gx[4], 197), (gx[4], 282)])
    s.label(gx[4] + 12, 246, "kubectl apply · rollout undo on failure", "start")

    # ---------------- VPS + namespace ----------------
    s.rect(380, 225, 1625, 1215, "#FFFFFF", "#232F3E", 2.5, 4)
    s.tag(380, 225, 600, 38, "#232F3E", "VPS 160.25.5.64 · Ubuntu 24.04 · k3s", ["ubuntu", "k3s"])
    s.rect(410, 280, 1565, 1135, "none", "#1F6FEB", 2, 4, dash="9 6")
    s.tag(410, 280, 330, 32, "#1F6FEB", "k3s namespace  mu", ["kubernetes"], size=14)

    BX, BW = 440, 1510
    s.band(BX, 325, BW, 180, "EDGE")
    s.band(BX, 525, BW, 375, "LOGIC LAYER")
    s.band(BX, 920, BW, 210, "DATA LAYER")
    s.band(BX, 1150, BW, 250, "OBSERVABILITY")

    # Edge
    s.tile(620, 390, "Edge nginx", "hostPort 80 / 8080 · LB", C["nginx"], ("si", "nginx"))
    s.tile(1000, 390, "Web", "Next.js · standalone", C["next"], ("si", "nextdotjs"))
    s.arrow([(656, 390), (962, 390)])
    s.label(809, 380, ":80 UI")

    # Logic
    s.tile(620, 700, "API ×2", "Go 1.x · hexagonal core", C["go"], ("si", "go"))
    s.tile(850, 700, "Worker", "Go · outbox consumer · attribution", C["go"], ("si", "go"), sub2="agent loop · remediation executor")
    s.tile(1070, 700, "migrate", "initContainer · schema", "#0E7490", ("si", "go"))
    s.arrow([(620, 478), (620, 662)])
    s.label(634, 544, "LB → 2 API pods", "start")
    s.badge(620, 570, 2)
    s.badge(895, 662, 9)

    # domain pipeline
    s.rect(1150, 545, 780, 175, "#FFFFFF", "#C4CAD4", 1.2, 8)
    s.text(1168, 570, "Domain pipeline · stdlib-only core, adapters swapped by config", 13.5, 700, "#374151")
    steps = ["Detect", "Measure SLI", "Ladder", "Blast radius", "Attribute", "Plan", "Safety gate", "Act / Verify"]
    for i, t in enumerate(steps):
        r, c = divmod(i, 4)
        hot = t in ("Safety gate", "Act / Verify")
        s.chevron(1166 + c * 189, 586 + r * 56, 196, 44, t,
                  "#FFF4E5" if hot else "#E8F0FE", "#F59E0B" if hot else "#93B4F5", fg="#7A3E00" if hot else "#1E3A8A")
    s.badge(1150, 545, 5)
    s.rect(1150, 735, 780, 150, "#FFFFFF", "#C4CAD4", 1.2, 8)
    s.text(1168, 760, "Guardrails & human approval", 13.5, 700, "#374151")
    x = 1168
    for t, f, st, fg in [("L0 observe", "#ECFDF5", "#A7F3D0", "#065F46"), ("L1 suggest", "#ECFDF5", "#A7F3D0", "#065F46"),
                         ("L2 act + named approval", "#FFFBEB", "#FDE68A", "#92400E"),
                         ("L3 low-risk auto only", "#FEF2F2", "#FECACA", "#991B1B")]:
        x += s.chip(x, 774, t, f, st, fg) + 10
    x = 1168
    for t in ["Kill switch → all L0", "9-guard safety chain", "Idempotency key", "Agent never approves / closes"]:
        x += s.chip(x, 812, t, "#F3F4F6", "#D1D5DB", "#374151") + 10
    s.text(1168, 868, "Approver role approves · budgets cap tool calls, tokens, steps · timeout escalates, never auto-approves", 12, 400, MUTED)

    # Data
    s.tile(850, 1015, "Postgres 18", "single instance · PVC", C["pg"], ("si", "postgresql"))
    s.text(1200, 985, "Tables", 12.5, 700, MUTED)
    x = 1200
    for t in ["incidents", "history (append-only)", "idempotency_keys", "outbox", "slo_settings"]:
        x += s.chip(x, 1000, t, "#EFF4FF", "#B9CCF9", "#1E3A8A", 12.5) + 8
    s.arrow([(620, 795), (620, 1015), (812, 1015)])
    s.label(700, 1005, "Sync write")
    s.badge(770, 1015, 7)
    s.arrow([(850, 795), (850, 976)], dashed=True)
    s.label(864, 860, "SKIP LOCKED outbox", "start")
    s.badge(850, 905, 8)
    s.arrow([(1070, 795), (1070, 1015), (888, 1015)])
    s.label(979, 1005, "schema migrate")

    # Observability
    s.tile(620, 1245, "OTel Collector", "OTLP in · fan-out", C["otel"], ("si", "opentelemetry"))
    s.rect(850, 1170, 520, 215, "#FFFFFF", "#C4CAD4", 1.2, 8)
    s.text(866, 1192, "Telemetry stores", 12.5, 700, MUTED)
    s.tile(940, 1260, "Prometheus", ":9090 · alerts", C["prom"], ("si", "prometheus"), size=64)
    s.tile(1110, 1260, "Loki", "logs · LogQL", C["loki"], ("si", "grafana"), size=64)
    s.tile(1280, 1260, "Tempo", "traces · TraceQL", C["tempo"], ("si", "grafana"), size=64)
    s.tile(1640, 1245, "Grafana", ":3001 · dashboards", C["graf"], ("si", "grafana"))
    s.arrow([(658, 1245), (848, 1245)])
    s.label(753, 1232, "metrics · logs", size=12)
    s.label(753, 1262, "traces", size=12)
    s.arrow([(1602, 1245), (1372, 1245)])
    s.label(1487, 1232, "PromQL / LogQL / TraceQL")
    s.badge(1487, 1262, 10)
    # OTLP lane from API + worker
    s.arrow([(584, 725), (495, 725), (495, 1245)], head=False)
    s.label(503, 980, "OTLP", "start", fill=BLUE, weight=700)
    s.label(503, 996, "api + worker", "start", size=11.5)

    # ---------------- Clients (left top) ----------------
    s.rect(30, 255, 300, 320, "#FFFFFF", "#C4CAD4", 1.2, 6)
    s.tag(30, 255, 120, 28, C["slate"], "Clients", [], size=14)
    s.users(100, 400)
    s.tile(250, 330, "Web UI", "Next.js · browser", C["next"], ("si", "nextdotjs"), size=64)
    s.tile(250, 470, "Mobile", "Expo · React Native APK", C["expo"], ("si", "expo"), size=64)
    s.arrow([(146, 400), (186, 400), (186, 330), (216, 330)])
    s.arrow([(186, 400), (186, 470), (216, 470)])
    s.arrow([(284, 330), (355, 330), (355, 390)], head=False)
    s.arrow([(284, 470), (355, 470), (355, 390)], head=False)
    s.arrow([(355, 390), (582, 390)])
    s.label(520, 380, "HTTPS")
    s.badge(445, 390, 1)

    # ---------------- Systems of record (left) ----------------
    s.rect(30, 600, 300, 840, "#FFFFFF", "#111827", 1.5, 4)
    s.rect(30, 600, 300, 52, "#111827", None, 0, 4)
    s.text(46, 622, "Systems of record", 16, 700, "#fff")
    s.text(46, 641, "simulated Kolapata world · read-only", 12, 400, "#D1D5DB")
    s.tile(180, 720, "Mesh objects", "fixtures/ · services, deps", C["slate"], ("g", "mesh"), size=64)
    s.tile(180, 880, "Change events", "Git · GitOps · K8s audit · flags", C["git"], ("si", "git"), size=64)
    s.tile(180, 1245, "Telemetry", "tools/replay_otlp.py", C["py"], ("si", "python"), size=64)
    s.text(180, 1120, "Replays OTLP metrics, logs and", 12, 400, MUTED, "middle")
    s.text(180, 1136, "traces on the scenario clock", 12, 400, MUTED, "middle")
    s.arrow([(216, 720), (300, 720), (300, 700), (582, 700)], head=True)
    s.arrow([(216, 880), (300, 880), (300, 720)], head=False)
    s.dot(300, 720)
    s.label(462, 682, "fixtures +", size=12)
    s.label(462, 696, "change events", size=12)
    s.badge(545, 700, 3)
    s.arrow([(216, 1245), (582, 1245)], dashed=True)
    s.dot(495, 1245)
    s.label(450, 1232, "OTLP replay")
    s.badge(540, 1245, 4)

    # ---------------- LLM (right) ----------------
    s.rect(2040, 560, 340, 270, "#FFFFFF", "#C4CAD4", 1.2, 6)
    s.tag(2040, 560, 190, 28, C["gem"], "Google Gemini", ["googlegemini"], size=13.5)
    s.text(2056, 620, "LLM reasoning · OpenAI-compat API · key pool", 11.5, 400, MUTED)
    ly = 665
    s.tile(2102, ly, "Gemini", "key pool", C["gem"], ("si", "googlegemini"), size=60)
    s.tile(2210, ly, "Replay", "recorded", "#0F766E", ("g", "replay"), size=60)
    s.tile(2318, ly, "Rules", "deterministic", C["slate"], ("g", "rules"), size=60)
    s.arrow([(2136, ly), (2174, ly)], dashed=True)
    s.arrow([(2244, ly), (2282, ly)], dashed=True)
    s.rect(2056, 760, 308, 54, "#FFF7ED", "#FDBA74", 1.2, 8, dash="5 4")
    s.text(2210, 780, "Circuit breaker · chain Gemini → replay → rules", 12.5, 700, "#9A3412", "middle")
    s.text(2210, 798, "429 / timeout / invalid output trips to next tier", 12, 400, "#9A3412", "middle")
    s.arrow([(1930, ly), (2070, ly)])
    s.label(1952, 647, "HTTPS", size=12)
    s.badge(1952, ly + 20, 6)

    # ---------------- Legend ----------------
    s.add('<g transform="translate(0 -50)">')
    s.rect(2040, 1000, 340, 480, "#FFFFFF", "#C4CAD4", 1.2, 6)
    s.text(2060, 1032, "Legend", 15, 700, INK)
    s.arrow([(2060, 1066), (2130, 1066)])
    s.text(2146, 1071, "Synchronous call (solid)", 13.5, 500, INK)
    s.arrow([(2060, 1104), (2130, 1104)], dashed=True)
    s.text(2146, 1109, "Async / replication / fallback", 13.5, 500, INK)
    s.badge(2095, 1142, 1)
    s.text(2146, 1147, "Numbered request flow", 13.5, 500, INK)
    s.rect(2062, 1170, 34, 34, C["slate"], None, 0, 9)
    s.text(2146, 1193, "Component tile (brand logo)", 13.5, 500, INK)
    s.rect(2062, 1216, 66, 26, "#111827", None, 0, 3)
    s.text(2146, 1235, "Systems of record (external)", 13.5, 500, INK)
    s.text(2060, 1276, "Numbered flow", 13.5, 700, INK)
    flow = ["1 Operator opens Web / Mobile; HTTPS to edge", "2 nginx: UI to web, API to 2 API pods",
            "3 Fixtures + change events read by adapters", "4 Telemetry replayed as OTLP to collector",
            "5 Pipeline: SLI, ladder, blast radius, attribute", "6 Gemini explains / proposes (breaker fallback)",
            "7 Incident, history, idempotency written (sync)", "8 Approved action queued in outbox (same tx)",
            "9 Worker claims (SKIP LOCKED), executes, verifies", "10 OTLP to stores; Grafana queries them"]
    for i, t in enumerate(flow):
        s.text(2060, 1298 + i * 17, t, 12, 400, "#374151")
    s.add('</g>')
    return s


def request_flow():
    s = Svg(2400, 710)
    s.text(40, 52, "Scenario A: request / incident flow", 26, 700, INK)
    s.text(40, 78, "Measure honestly, attribute with cited evidence, plan from the recovery ladder, act only through the safety chain with human approval.", 14, 400, MUTED)
    groups = [("DETECT", 40, 700), ("DECIDE", 710, 1140), ("HUMAN + ACT", 1150, 2360)]
    for t, x0, x1 in groups:
        s.rect(x0, 110, x1 - x0, 420, "#FAFBFD", "#C4CAD4", 1.2, 6)
        s.text(x0 + 16, 136, t, 14, 700, "#667085", extra='letter-spacing="1.4"')
    xs = [130, 350, 570, 790, 1010, 1230, 1450, 1670, 1890, 2110, 2300]
    # 10 steps; group boundaries fit: 1-3 detect, 4-6 decide, 7-10 act
    steps = [
        ("Scenario run", "replay_otlp.py + fixtures", C["py"], ("si", "python"), "Load generator replays", "OTLP + change events"),
        ("Edge SLI", "OTel Collector · Prometheus", C["otel"], ("si", "opentelemetry"), "User-visible SLI,", "exclusions explained"),
        ("Ladder", "Go · burn-rate ladders", C["go"], ("si", "go"), "14.2% errors = 142x", "burn, page ladder"),
        ("Attribution", "Gemini → replay → rules", C["gem"], ("si", "googlegemini"), "Culprit commit with", "cited evidence + ruled-out"),
        ("Plan", "Go · recovery ladder", C["go"], ("si", "go"), "Revert PR / rollback", "ranked by blast radius"),
        ("Safety gate", "9-guard chain · L0-L3", C["slate"], ("g", "rules"), "First refusal stops;", "kill switch honoured"),
        ("Approval", "Next.js / Expo · approver", C["next"], ("si", "nextdotjs"), "Named human approves", "Idempotency-Key"),
        ("Outbox", "Postgres 18 · transactional", C["pg"], ("si", "postgresql"), "Action + history in one", "tx; replay is exactly-once"),
        ("Execute + verify", "Worker · SKIP LOCKED", C["go"], ("si", "go"), "Re-check guards, run", "remediation, verify SLI"),
        ("Close", "Human · append-only history", C["green"], ("g", "mesh"), "Human resolves; Grafana", "traces the whole chain"),
    ]
    xs = [120 + i * 224 for i in range(10)]
    cy = 290
    for i, (t, sub, col, spec, d1, d2) in enumerate(steps):
        x = xs[i]
        s.tile(x, cy, t, sub, col, spec)
        s.badge(x - 30, cy - 36, i + 1)
        s.text(x, cy + 130, d1, 12.5, 400, "#374151", "middle")
        s.text(x, cy + 146, d2, 12.5, 400, "#374151", "middle")
        if i < 9:
            s.arrow([(x + 40, cy), (xs[i + 1] - 40, cy)], dashed=(i == 0))
    s.label((xs[0] + xs[1]) / 2, cy - 12, "OTLP", size=12)
    s.label((xs[6] + xs[7]) / 2, cy - 12, "202", size=12)
    s.label((xs[7] + xs[8]) / 2, cy - 12, "claim", size=12)
    # audit bar
    s.rect(40, 560, 2320, 120, "#FFFFFF", "#C4CAD4", 1.2, 6)
    s.text(60, 590, "Across every step", 13.5, 700, "#667085")
    s.chip(60, 606, "Every transition appended to history (never updated)", "#EFF4FF", "#B9CCF9", "#1E3A8A", 13.5, 30)
    s.chip(600, 606, "Idempotency-Key: same key = one effect", "#EFF4FF", "#B9CCF9", "#1E3A8A", 13.5, 30)
    s.chip(980, 606, "OTel spans per stage → Tempo; metrics → Prometheus; logs → Loki", "#FFF7ED", "#FDBA74", "#9A3412", 13.5, 30)
    s.chip(60, 644, "AI explains and proposes; code decides and enforces", "#ECFDF5", "#A7F3D0", "#065F46", 13.5, 30)
    s.chip(620, 644, "LLM failure degrades to rules, never blocks the loop", "#ECFDF5", "#A7F3D0", "#065F46", 13.5, 30)
    s.arrow([(xs[9], 470), (xs[9], 558)], dashed=True)
    s.label(xs[9] + 12, 520, "audit + traces", "start", size=12)
    return s


if __name__ == "__main__":
    for name, fn in [("architecture.svg", architecture), ("request-flow.svg", request_flow)]:
        with open(os.path.join(HERE, name), "w", encoding="utf-8") as f:
            f.write(fn().render())
        print("wrote", name)
