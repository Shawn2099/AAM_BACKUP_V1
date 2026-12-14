# Read-only SQL on a COPY of aam.db: python -I ft_dbq.py <folder holding aam.db copy> "<select ...>"  (tab-separated output)
import sqlite3, sys
if not sys.argv[2].lstrip().lower().startswith("select"):
    sys.exit("only SELECT")
c = sqlite3.connect("file:" + sys.argv[1].rstrip("/\\") + "/aam.db?mode=ro", uri=True)
cur = c.execute(sys.argv[2])
print("\t".join(d[0] for d in cur.description))
for r in cur:
    print("\t".join("" if v is None else str(v).replace("\t", " ").replace("\n", " ") for v in r))
