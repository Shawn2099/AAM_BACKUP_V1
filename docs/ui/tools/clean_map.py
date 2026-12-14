"""Redraw the map of a saved dashboard screen (joined wires, no crossing) and enlarge small text.

Usage: python -I clean_map.py <in.html> <out.html>   (screen with two FY folder rows)
"""
import re
import sys

CSS = """
    .map { display: grid; gap: 1.25rem; }
    .map-src, .map-dst { display: flex; flex-direction: column; gap: 1.25rem; }
    .map-wires { display: none; }
    @media (min-width: 1024px) {
      .map { grid-template-columns: 340px 160px minmax(0, 1fr); gap: 0; height: 460px; }
      .map-src { display: block; position: relative; }
      .map-src > .src-head { position: absolute; left: 24px; right: 24px; top: 28px; }
      .map-src > .src-row { position: absolute; left: 24px; right: 24px; height: 64px; }
      .map-src > .row-1 { top: 158px; }
      .map-src > .row-2 { top: 238px; }
      .map-src > .src-foot { position: absolute; left: 24px; right: 24px; bottom: 24px; }
      .map-wires { display: block; position: relative; margin-left: -24px; width: 184px; }
      .map-dst > article { height: 220px; justify-content: space-between; }
    }
"""


def row(n, name, files):
    return (f'<div class="src-row row-{n} bg-white/10 rounded-xl px-4 py-3 flex items-center justify-between gap-3">'
            f'<span class="text-[19px] font-bold whitespace-nowrap">{name}</span>'
            f'<span class="text-[15px] text-right tabular-nums">{files} files<br>in the last backup</span></div>')


def pill(top, time):
    return (f'<span class="absolute right-3 inline-flex items-center gap-1 px-3 py-1 rounded-full bg-ok-bg border border-ok-line '
            f'text-ok text-[15px] font-semibold tabular-nums" style="top:{top}px">'
            f'<span class="material-symbols-outlined text-[18px]">check</span>{time}</span>')


def main(src, out):
    s = open(src, encoding="utf-8").read()
    start = s.index('<div class="grid grid-cols-1 lg:grid-cols-12')
    end = s.index("<!-- Two Destination Cards -->")
    dst_open = '<div class="lg:col-span-6 flex flex-col gap-5">'
    # Rows 1 and 2 are centred at y=190 and y=270; the cards at y=110 and y=350.
    # The wire column starts 24px inside the source card, so each wire leaves its own folder row.
    wires = """<svg width="184" height="460" viewBox="0 0 184 460" fill="none" aria-hidden="true">
              <g stroke="#0d6e45" stroke-width="3" stroke-linecap="round">
                <path d="M 6 190 H 36 C 66 190, 58 230, 88 230"/>
                <path d="M 6 270 H 36 C 66 270, 58 230, 88 230"/>
                <path d="M 88 230 C 136 230, 120 110, 174 110"/>
                <path d="M 88 230 C 136 230, 120 350, 174 350"/>
              </g>
              <g fill="#0d6e45"><polygon points="170,103 184,110 170,117"/><polygon points="170,343 184,350 170,357"/></g>
              <g fill="#0d6e45" stroke="#ffffff" stroke-width="2"><circle cx="6" cy="190" r="6"/><circle cx="6" cy="270" r="6"/><circle cx="88" cy="230" r="7"/></g>
            </svg>"""
    new = f"""<div class="map">
          <div class="map-src bg-navy text-white rounded-2xl p-6 lg:p-0 shadow-md">
            <div class="src-head">
              <div class="flex items-center justify-between mb-3">
                <span class="material-symbols-outlined text-[32px]">folder</span>
                <span class="px-3 py-1 rounded-full bg-white/15 text-[15px] font-semibold">D:\</span>
              </div>
              <h2 class="text-[22px] font-bold">The main server</h2>
            </div>
            {row(1, "FY26-27", "14,820")}
            {row(2, "FY27-28", "120")}
            <p class="src-foot text-[15px] pt-3 border-t border-white/20">AAM Backup copies only FY folders.</p>
          </div>
          <div class="map-wires">
            {wires}
            {pill(52, "21:45")}
            {pill(376, "21:46")}
          </div>
          """
    s = s[:start] + new + s[end:].replace(dst_open, '<div class="map-dst">', 1)
    s = s.replace("  </style>", CSS + "  </style>", 1)
    # larger text everywhere
    s = s.replace("text-sm", "text-[17px]").replace("text-xs", "text-[15px]").replace("text-[11px]", "text-[15px]")
    s = s.replace("text-base font-bold", "text-[21px] font-bold")
    s = s.replace('<button type="button" class="', '<button type="button" class="min-h-[44px] ')
    s = s.replace("<summary class=\"", "<summary class=\"py-2.5 ")
    for day in ("Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"):
        s = s.replace(f">{day}<span", f">{day[:3]}<span")
    # phone: let the week table fit
    s = s.replace("py-4 px-2 text-center", "py-4 px-0.5 sm:px-2 text-center").replace("py-2.5 px-2 text-center", "py-2.5 px-0.5 sm:px-2 text-center")
    # phone: icons only and two-letter days, so seven days fit without side scroll
    a, b = s.index("<!-- This week table"), s.index("<!-- Recent backups & Reports")
    t = s[a:b].replace("</span>Safe</span>", '</span><span class="sr-only sm:not-sr-only">Safe</span></span>')
    t = t.replace("px-2.5 py-1 rounded-full", "px-1 sm:px-2.5 py-1 rounded-full").replace("p-5 sm:p-6", "px-2 py-4 sm:p-6")
    t = t.replace("py-2.5 pr-4 w-36", "py-2.5 sm:pr-4 sm:w-36").replace("py-4 pr-4 font-bold", "py-4 pr-1 sm:pr-4 font-bold")
    t = t.replace("block font-normal text-[15px]", "hidden sm:block font-normal text-[15px]")
    for day in ("Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"):
        t = t.replace(f">{day}<span", f'>{day[:2]}<span class="hidden sm:inline">{day[2]}</span><span')
    s = s[:a] + t + s[b:]
    open(out, "w", encoding="utf-8", newline="\n").write(s)


if __name__ == "__main__":
    main(*sys.argv[1:])
