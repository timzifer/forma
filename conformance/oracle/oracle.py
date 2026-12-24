"""Answers questions about fonts with HarfBuzz, one JSON object a line."""
import json
import sys
import time

import uharfbuzz as hb

fonts = {}


def font(q):
    key = (q["font"], q.get("index", 0), json.dumps(q.get("vars"), sort_keys=True))
    if key not in fonts:
        if len(fonts) > 64:
            fonts.clear()
        face = hb.Face(hb.Blob.from_file_path(q["font"]), q.get("index", 0))
        f = hb.Font(face)
        if q.get("vars"):
            f.set_variations(q["vars"])
        fonts[key] = f
    return fonts[key]


def pen(out):
    fs = hb.DrawFuncs()
    fs.set_move_to_func(lambda x, y, d: out.append(["M", x, y]))
    fs.set_line_to_func(lambda x, y, d: out.append(["L", x, y]))
    fs.set_quadratic_to_func(lambda a, b, x, y, d: out.append(["Q", a, b, x, y]))
    fs.set_cubic_to_func(lambda a, b, c, d, x, y, _: out.append(["C", a, b, c, d, x, y]))
    fs.set_close_path_func(lambda d: out.append(["Z"]))
    return fs


def glyphs(q):
    f = font(q)
    out = []
    for g in q["glyphs"]:
        shape = []
        f.draw_glyph(g, pen(shape))
        e = f.get_glyph_extents(g)
        out.append({"advance": f.get_glyph_h_advance(g), "vadvance": f.get_glyph_v_advance(g), "vorigin": f.get_glyph_v_origin(g)[1:],
                    "shape": shape, "extents": e and [e.x_bearing, e.y_bearing, e.width, e.height]})
    return out


def cmap(q):
    f = font(q)
    return [[c, f.get_nominal_glyph(c) or 0] for c in sorted(f.face.unicodes)[: q.get("max", 1 << 30)]]


def shape(q):
    f = font(q)
    b = hb.Buffer()
    b.add_utf8(q["text"].encode("utf-8", "surrogatepass"), q.get("start", 0), q.get("length", -1))
    if "flags" in q:
        b.flags = hb.BufferFlags(q["flags"])
    for k in ("direction", "script", "language"):
        if q.get(k):
            setattr(b, k, q[k])
    b.guess_segment_properties()
    features = {}
    for tag, start, end, value in q.get("features") or []:
        features.setdefault(tag, []).append((start, end or 0xFFFFFFFF, value))
    hb.shape(f, b, features)
    return {
        "script": b.script, "direction": b.direction,
        "glyphs": [[i.codepoint, i.cluster, p.x_advance, p.y_advance, p.x_offset, p.y_offset, int(i.flags) & 1]
                   for i, p in zip(b.glyph_infos, b.glyph_positions or [])],
    }


def time_lines(q):
    """Shapes each line once and says how long that took, and how long as many
    calls with nothing to shape take. The text is in the buffer before the clock
    starts."""
    f, b, clock = font(q), hb.Buffer(), time.perf_counter_ns

    def run(lines):
        total, n = 0, 0
        for line in lines:
            b.clear_contents()
            b.add_str(line)
            b.script, b.language, b.direction = q["script"], q["language"], q["direction"]
            start = clock()
            hb.shape(f, b)
            total += clock() - start
            n += len(b)
        return total, n

    ns, n = run(q["lines"])
    return {"ns": ns, "glyphs": n, "calls": run([""] * len(q["lines"]))[0]}


kinds = {"time": time_lines, "glyphs": glyphs, "cmap": cmap, "shape": shape, "version": lambda q: hb.version_string(),
         "info": lambda q: {"upem": font(q).face.upem, "count": font(q).face.glyph_count}}


def answer(x):
    try:
        return kinds[x["kind"]](x)
    except MemoryError:  # HarfBuzz gave up
        return None


for line in sys.stdin:
    q = json.loads(line)
    try:
        r = [answer(x) for x in q]
    except Exception as e:  # the test shows it
        r = {"error": repr(e)}
    print(json.dumps(r), flush=True)
