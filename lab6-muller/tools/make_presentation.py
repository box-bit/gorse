#!/usr/bin/env python3
"""Builds Lab6_Presentation_Muller.odp (slides) and .odt (same text) from one content list.
Writes flat OpenDocument XML, then LibreOffice converts it:  python3 make_presentation.py OUTDIR"""
import sys, subprocess, pathlib
from xml.sax.saxutils import escape as E

B = "https://github.com/box-bit/gorse"
# slide = (title, [blocks]); block = ("p",text) ("b",[bullets]) ("t",[header],[rows]) ("c",code) ("q",text)
SLIDES = [
 ("Lab 6: Code Smells and Technical Debt", [
   ("p", "Project: Gorse (server and worker packages)"),
   ("p", "Student: Ondra Muller"),
   ("p", "Stakeholder: Maya, the technical-debt manager")]),
 ("Who asked, and what is the goal?", [
   ("q", "Maya has little time. She cannot fix everything. She wants small improvements that are worth it."),
   ("p", "My goal: look at the server and worker packages. Find code that makes future changes expensive. Pick one small fix. Do not change what the program does.")]),
 ("My two questions", [
   ("b", ["Q1: Which code in server and worker will make future changes expensive?",
          "Q2: Does my change make the code cheaper to change? Does it still work the same?"]),
   ("p", "I measure: copied code, long functions, many parameters, and old commits that had to change many places.")]),
 ("Smells I looked for", [
   ("t", ["Smell", "How I check it"], [
     ["Duplicated Code", "tool: dupl, then I read the copies"],
     ["Long Method", "tool: funlen, gocyclo, gocognit, nestif"],
     ["Long Parameter List", "tool: revive (argument-limit)"],
     ["Shotgun Surgery", "no tool rule. I read old commits and the code."]]),
   ("p", "A smell is only a guess until I read the code.")]),
 ("How I checked", [
   ("b", ["Tool: golangci-lint v2.15.0 (GitHub Actions workflow)",
          "Code: the server and worker packages, without test files",
          "Baseline commit: e88ebe01",
          "My teammate already did the master package, so I took other code",
          "Every number comes from a GitHub Actions run on the fork"])]),
 ("What the tool found: 52 findings", [
   ("t", ["Rule", "Findings"], [
     ["dupl (copied code)", "18"], ["funlen (long function)", "10"], ["gocognit (hard to follow)", "10"],
     ["revive (many parameters)", "8"], ["gocyclo (many paths)", "4"], ["nestif (deep nesting)", "2"]]),
   ("p", "A big count does not mean a big problem. I had to read the code.")]),
 ("Three candidates I read", [
   ("t", ["ID", "Code", "What I think"], [
     ["C1", "Connect to the data and cache store (in Sync)", "Real problem. Same code 4 times."],
     ["C2", "REST routes in rest.go (14 dupl findings)", "Probably a false alarm. Only route descriptions."],
     ["C3", "NewWorker has 8 parameters", "Small. It is called in only 1 place."]])]),
 ("The problem I picked (C1)", [
   ("c", "if the data store changed {\n    if it is SQLite: go through the master\n    else: data.Open(...)\n}\n// the same for the cache store\n// the same again in server.go"),
   ("b", ["Written 4 times: data and cache, in server and in worker",
          "3 old pull requests had to edit all the copies (#896, #1141, #1142)",
          "The copies already differ: the server logs the wrong store name"])]),
 ("What to fix first?", [
   ("t", ["Candidate", "Cost if I do nothing", "Effort and risk", "Decision"], [
     ["C1", "High. 4 edits for each change.", "Small. One new file.", "Fix now"],
     ["C2", "Low", "Medium", "Do not fix"],
     ["C3", "Medium, only for new options", "Medium", "Later"]]),
   ("p", "I did not choose by the biggest warning count.")]),
 ("What I changed", [
   ("b", ["Refactoring: Extract Function",
          "New file storage/connect/connect.go with DataStore and CacheStore",
          "Server.Sync and Worker.Sync now call these two functions",
          "First I added 6 tests (3 per package). They passed on the old code.",
          "I broke the code on purpose once. A new test failed. Good."])]),
 ("Before and after", [
   ("t", ["Measure", "Before", "After"], [
     ["All findings", "52", "47"], ["dupl findings", "18", "14"], ["funlen findings", "10", "9"],
     ["Places with the connect code", "4", "2"],
     ["Server.Sync cognitive complexity", "38", "28"],
     ["Worker.Sync cognitive complexity", "49", "39"]]),
   ("p", "Same tool and same settings. The new package is also scanned.")]),
 ("Does it still work?", [
   ("b", ["Tests for server and worker: 56 passed before (without new tests)",
          "After my change: 62 passed, 0 failed",
          "The new tests check the direct connection and both error cases",
          "The tests do not use real MongoDB or Redis servers, so they are only evidence"])]),
 ("My answers", [
   ("b", ["Q1: The store connection code is the best target. It exists 4 times and old changes had to edit all of it. The big dupl count in rest.go is not the real problem.",
          "Q2: Yes, for this part. A change now goes in one file. The tests pass. This is not a proof."])]),
 ("What I can not say", [
   ("b", ["Both Sync functions are still complex",
          "Worker.Sync still shows 47 statements. funlen does not count code in else blocks.",
          "DataStore and CacheStore still look alike. I did not join them.",
          "I fixed one log message. This is the only visible change.",
          "I did not measure real developer time. The benefit is an expectation."])]),
 ("My commits", [
   ("t", ["Commit", "What", "GitHub run", "Result"], [
     ["e88ebe01", "baseline", "50168545609", "52 findings, 56 tests ok"],
     ["5abd1854", "new tests", "50168637482", "52 findings, 62 tests ok"],
     ["59cdb24b", "my refactoring", "50168691311", "47 findings, 62 tests ok"]]),
   ("p", "All runs passed. Full links are in lab6-muller/LAB6_ANALYSIS.md.")]),
]

def sty_common(cell=18):
    return """
<style:style style:name="Tbl" style:family="table"><style:table-properties style:width="25cm" table:align="left"/></style:style>
<style:style style:name="Tc" style:family="table-cell"><style:table-cell-properties fo:padding="0.15cm" fo:border="0.03cm solid #9aa5b1" fo:background-color="#ffffff"/><style:text-properties fo:font-size="CELLpt"/></style:style>
<style:style style:name="Th" style:family="table-cell"><style:table-cell-properties fo:padding="0.15cm" fo:border="0.03cm solid #9aa5b1" fo:background-color="#dbe7f5"/><style:text-properties fo:font-size="CELLpt" fo:font-weight="bold" fo:color="#1f3a5f"/></style:style>
<style:style style:name="Pc" style:family="paragraph"><style:text-properties style:font-name="Liberation Mono" fo:font-size="16pt"/></style:style>
<style:style style:name="Ph" style:family="paragraph"><style:text-properties fo:font-weight="bold" fo:font-size="CELLpt" fo:color="#1f3a5f"/></style:style>
<style:style style:name="Pt" style:family="paragraph"><style:text-properties fo:font-size="CELLpt"/></style:style>
<text:list-style style:name="Lb"><text:list-level-style-bullet text:level="1" text:bullet-char="•"><style:list-level-properties text:space-before="0cm" text:min-label-width="0.9cm" text:list-level-position-and-space-mode="label-alignment"><style:list-level-label-alignment text:label-followed-by="listtab" text:list-tab-stop-position="0.9cm" fo:text-indent="-0.9cm" fo:margin-left="0.9cm"/></style:list-level-properties></text:list-level-style-bullet></text:list-style>""".replace("CELL", str(cell))

def sp(l):
    n = len(l) - len(l.lstrip(' '))
    return (f'<text:s text:c="{n}"/>' if n else '') + E(l.lstrip(' '))

def table(h, rows, name):
    n = len(h)
    x = f'<table:table table:name="{name}" table:style-name="Tbl">' + "".join('<table:table-column/>' for _ in h)
    x += '<table:table-row>' + "".join(f'<table:table-cell table:style-name="Th" office:value-type="string"><text:p text:style-name="Ph">{E(c)}</text:p></table:table-cell>' for c in h) + '</table:table-row>'
    for r in rows:
        x += '<table:table-row>' + "".join(f'<table:table-cell table:style-name="Tc" office:value-type="string"><text:p text:style-name="Pt">{E(c)}</text:p></table:table-cell>' for c in r) + '</table:table-row>'
    return x + '</table:table>'

NS = ('xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:style="urn:oasis:names:tc:opendocument:xmlns:style:1.0" '
      'xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0" '
      'xmlns:draw="urn:oasis:names:tc:opendocument:xmlns:drawing:1.0" xmlns:fo="urn:oasis:names:tc:opendocument:xmlns:xsl-fo-compatible:1.0" '
      'xmlns:svg="urn:oasis:names:tc:opendocument:xmlns:svg-compatible:1.0" xmlns:presentation="urn:oasis:names:tc:opendocument:xmlns:presentation:1.0" '
      'xmlns:xlink="http://www.w3.org/1999/xlink" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:meta="urn:oasis:names:tc:opendocument:xmlns:meta:1.0" office:version="1.3"')

def fodp():
    W, H = 28, 15.75
    s = f'<?xml version="1.0" encoding="UTF-8"?>\n<office:document {NS} office:mimetype="application/vnd.oasis.opendocument.presentation">'
    s += '<office:meta><dc:title>Lab 6 - Code Smells and Technical Debt (Ondra Muller)</dc:title></office:meta>'
    s += '<office:font-face-decls><style:font-face style:name="Liberation Sans" svg:font-family="\'Liberation Sans\'"/><style:font-face style:name="Liberation Mono" svg:font-family="\'Liberation Mono\'"/></office:font-face-decls>'
    s += '<office:automatic-styles>' + sty_common(20)
    s += f'<style:page-layout style:name="PL"><style:page-layout-properties fo:page-width="{W}cm" fo:page-height="{H}cm" fo:margin-top="0cm" fo:margin-bottom="0cm" fo:margin-left="0cm" fo:margin-right="0cm" style:print-orientation="landscape"/></style:page-layout>'
    s += '<style:style style:name="dp1" style:family="drawing-page"><style:drawing-page-properties draw:background-size="border" draw:fill="solid" draw:fill-color="#ffffff"/></style:style>'
    s += '<style:style style:name="gBar" style:family="graphic"><style:graphic-properties draw:stroke="none" draw:fill="solid" draw:fill-color="#1f3a5f"/></style:style>'
    s += '<style:style style:name="gTitle" style:family="graphic"><style:graphic-properties draw:stroke="none" draw:fill="none" draw:textarea-vertical-align="middle" fo:padding="0cm"/><style:paragraph-properties fo:text-align="start"/></style:style>'
    s += '<style:style style:name="gBody" style:family="graphic"><style:graphic-properties draw:stroke="none" draw:fill="none" draw:textarea-vertical-align="top" draw:auto-grow-height="false" fo:padding="0cm"/></style:style>'
    s += '<style:style style:name="gCode" style:family="graphic"><style:graphic-properties draw:stroke="none" draw:fill="solid" draw:fill-color="#eef1f5" draw:textarea-vertical-align="top" fo:padding="0.3cm"/></style:style>'
    s += '<style:style style:name="gQuote" style:family="graphic"><style:graphic-properties draw:stroke="none" draw:fill="solid" draw:fill-color="#eaf1fb" draw:textarea-vertical-align="middle" fo:padding="0.4cm"/></style:style>'
    s += '<style:style style:name="Pti" style:family="paragraph"><style:text-properties fo:font-size="30pt" fo:font-weight="bold" fo:color="#ffffff"/></style:style>'
    s += '<style:style style:name="Pb" style:family="paragraph"><style:paragraph-properties fo:margin-bottom="0.35cm"/><style:text-properties fo:font-size="24pt" fo:color="#222222"/></style:style>'
    s += '<style:style style:name="Pbig" style:family="paragraph"><style:paragraph-properties fo:margin-bottom="0.6cm"/><style:text-properties fo:font-size="28pt" fo:color="#222222"/></style:style>'
    s += '<style:style style:name="Pw" style:family="paragraph"><style:paragraph-properties fo:margin-bottom="0.5cm"/><style:text-properties fo:font-size="26pt" fo:color="#dbe7f5"/></style:style>'
    s += '<style:style style:name="Pq" style:family="paragraph"><style:text-properties fo:font-size="22pt" fo:font-style="italic" fo:color="#1f3a5f"/></style:style>'
    s += '</office:automatic-styles>'
    s += f'<office:master-styles><style:master-page style:name="M" style:page-layout-name="PL" draw:style-name="dp1"/></office:master-styles>'
    s += '<office:body><office:presentation>'
    for i, (title, blocks) in enumerate(SLIDES):
        s += f'<draw:page draw:name="Slide {i+1}" draw:style-name="dp1" draw:master-page-name="M">'
        if i == 0:
            s += f'<draw:frame draw:style-name="gBar" svg:x="0cm" svg:y="0cm" svg:width="{W}cm" svg:height="{H}cm"><draw:text-box/></draw:frame>'
            s += f'<draw:frame draw:style-name="gTitle" svg:x="2cm" svg:y="2.2cm" svg:width="24cm" svg:height="4.5cm"><draw:text-box><text:p text:style-name="Pti">{E(title)}</text:p></draw:text-box></draw:frame>'
            body = "".join(f'<text:p text:style-name="Pw">{E(b[1])}</text:p>' for b in blocks)
            s += f'<draw:frame draw:style-name="gTitle" svg:x="2cm" svg:y="7.5cm" svg:width="24cm" svg:height="6cm"><draw:text-box>{body}</draw:text-box></draw:frame>'
        else:
            s += f'<draw:frame draw:style-name="gBar" svg:x="0cm" svg:y="0cm" svg:width="{W}cm" svg:height="2.6cm"><draw:text-box/></draw:frame>'
            s += f'<draw:frame draw:style-name="gTitle" svg:x="1.5cm" svg:y="0.2cm" svg:width="25cm" svg:height="2.2cm"><draw:text-box><text:p text:style-name="Pti">{E(title)}</text:p></draw:text-box></draw:frame>'
            y = 3.4
            for k, b in enumerate(blocks):
                kind = b[0]
                if kind == "p":
                    h = 2.0 if len(b[1]) < 70 else 3.4
                    s += f'<draw:frame draw:style-name="gBody" svg:x="1.5cm" svg:y="{y}cm" svg:width="25cm" svg:height="{h}cm"><draw:text-box><text:p text:style-name="Pb">{E(b[1])}</text:p></draw:text-box></draw:frame>'; y += h + 0.2
                elif kind == "q":
                    s += f'<draw:frame draw:style-name="gQuote" svg:x="1.5cm" svg:y="{y}cm" svg:width="25cm" svg:height="3.6cm"><draw:text-box><text:p text:style-name="Pq">{E(b[1])}</text:p></draw:text-box></draw:frame>'; y += 4.0
                elif kind == "b":
                    n = len(b[1]); long = sum(len(t) for t in b[1]) > 330
                    items = "".join(f'<text:list-item><text:p text:style-name="Pb">{E(t)}</text:p></text:list-item>' for t in b[1])
                    import math; h = sum(math.ceil(len(x)/62) for x in b[1]) * 1.05 + 0.5 * n + 0.3
                    s += f'<draw:frame draw:style-name="gBody" svg:x="1.5cm" svg:y="{y}cm" svg:width="25cm" svg:height="{h}cm"><draw:text-box><text:list text:style-name="Lb">{items}</text:list></draw:text-box></draw:frame>'; y += h
                elif kind == "c":
                    lines = b[1].count("\n") + 1; h = 0.72 * lines + 0.8
                    code = "".join(f'<text:p text:style-name="Pc">{sp(l)}</text:p>' for l in b[1].split("\n"))
                    s += f'<draw:frame draw:style-name="gCode" svg:x="1.5cm" svg:y="{y}cm" svg:width="25cm" svg:height="{h}cm"><draw:text-box>{code}</draw:text-box></draw:frame>'; y += h + 0.4
                elif kind == "t":
                    import math; cw = 25 / len(b[1]) * 2.4; h = sum(max(math.ceil(len(c) / cw) for c in r) * 0.8 + 0.3 for r in [b[1]] + b[2]) + 0.2
                    s += f'<draw:frame svg:x="1.5cm" svg:y="{y}cm" svg:width="25cm" svg:height="{h}cm"><table:table table:name="T{i}{k}" table:style-name="Tbl">'.replace('<table:table table:name','<draw:object-ole-placeholder/><table:table table:name') if False else ''
                    s += f'<draw:frame svg:x="1.5cm" svg:y="{y}cm" svg:width="25cm" svg:height="{h}cm"><table:table table:name="T{i}{k}" table:style-name="Tbl">'
                    s += table(b[1], b[2], f"X{i}{k}")[len(f'<table:table table:name="X{i}{k}" table:style-name="Tbl">'):]
                    s += '</draw:frame>'; y += h + 0.4
        s += '</draw:page>'
    s += '</office:presentation></office:body></office:document>'
    return s

def fodt():
    s = f'<?xml version="1.0" encoding="UTF-8"?>\n<office:document {NS} office:mimetype="application/vnd.oasis.opendocument.text">'
    s += '<office:meta><dc:title>Lab 6 - Code Smells and Technical Debt (Ondra Muller)</dc:title></office:meta>'
    s += '<office:font-face-decls><style:font-face style:name="Liberation Sans" svg:font-family="\'Liberation Sans\'"/><style:font-face style:name="Liberation Mono" svg:font-family="\'Liberation Mono\'"/></office:font-face-decls>'
    s += '<office:automatic-styles>' + sty_common(10).replace('width="25cm"', 'width="16.5cm"')
    s += '<style:style style:name="H1" style:family="paragraph"><style:paragraph-properties fo:margin-top="0.5cm" fo:margin-bottom="0.2cm" fo:break-before="auto"/><style:text-properties fo:font-size="16pt" fo:font-weight="bold" fo:color="#1f3a5f"/></style:style>'
    s += '<style:style style:name="Tt" style:family="paragraph"><style:text-properties fo:font-size="24pt" fo:font-weight="bold" fo:color="#1f3a5f"/></style:style>'
    s += '<style:style style:name="Pn" style:family="paragraph"><style:paragraph-properties fo:margin-bottom="0.2cm"/><style:text-properties fo:font-size="11pt"/></style:style>'
    s += '<style:style style:name="Pi" style:family="paragraph"><style:paragraph-properties fo:margin-left="0.6cm"/><style:text-properties fo:font-size="11pt" fo:font-style="italic"/></style:style>'
    s += '<style:style style:name="Pcn" style:family="paragraph"><style:paragraph-properties fo:background-color="#eef1f5" fo:padding="0.1cm"/><style:text-properties style:font-name="Liberation Mono" fo:font-size="9pt"/></style:style>'
    s += '</office:automatic-styles><office:body><office:text>'
    for i, (title, blocks) in enumerate(SLIDES):
        s += f'<text:p text:style-name="{"Tt" if i == 0 else "H1"}">{E(title if i == 0 else f"{i}. {title}")}</text:p>'
        for k, b in enumerate(blocks):
            if b[0] == "p": s += f'<text:p text:style-name="Pn">{E(b[1])}</text:p>'
            elif b[0] == "q": s += f'<text:p text:style-name="Pi">{E(b[1])}</text:p>'
            elif b[0] == "b": s += '<text:list text:style-name="Lb">' + "".join(f'<text:list-item><text:p text:style-name="Pn">{E(t)}</text:p></text:list-item>' for t in b[1]) + '</text:list>'
            elif b[0] == "c": s += "".join(f'<text:p text:style-name="Pcn">{sp(l)}</text:p>' for l in b[1].split("\n"))
            elif b[0] == "t":
                t = table(b[1], b[2], f"T{i}{k}")
                s += t.replace('text:style-name="Pt"', 'text:style-name="Pn"').replace('text:style-name="Ph"', 'text:style-name="Pn"')
    return s + '</office:text></office:body></office:document>'

if __name__ == "__main__":
    out = pathlib.Path(sys.argv[1]); out.mkdir(parents=True, exist_ok=True)
    x = fodp().replace('Pw', 'Pbig')
    (out / "Lab6_Presentation_Muller.fodp").write_text(x, encoding="utf-8")
    (out / "Lab6_Presentation_Muller.fodt").write_text(fodt(), encoding="utf-8")
    for f, fmt in (("fodp", "odp"), ("fodt", "odt")):
        subprocess.run(["soffice", "--headless", "--convert-to", fmt, "--outdir", str(out), str(out / f"Lab6_Presentation_Muller.{f}")], check=True, capture_output=True)
        (out / f"Lab6_Presentation_Muller.{f}").unlink()
