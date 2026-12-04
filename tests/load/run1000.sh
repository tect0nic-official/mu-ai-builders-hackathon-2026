#!/usr/bin/env bash
B=${B:-http://160.25.5.64:8080}; S=$(dirname "$0"); OUT=$S/run1000.tsv; : > $OUT
seq 1 1000 | xargs -P 4 -I{} bash -c 's=$(printf ABCDEFGH | cut -c$(( ({} % 8) + 1 ))); r=$(curl -s -m 30 -o /dev/null -w "%{http_code}\t%{time_total}" -X POST -H "X-Actor: loadtest" -H "X-Role: operator" -H "Idempotency-Key: k1000-$$-{}-$RANDOM" '"$B"'/scenarios/$s/run); printf "%s\t%s\n" "$s" "$r"' >> $OUT
python3 - "$OUT" <<'PY'
import sys,collections
rows=[l.split("\t") for l in open(sys.argv[1]) if l.strip()]
codes=collections.Counter(r[1] for r in rows); t=sorted(float(r[2])*1000 for r in rows)
q=lambda p:t[min(len(t)-1,int(p*len(t)))]
print(f"requests={len(rows)} codes={dict(codes)}")
print(f"latency ms p50={q(.5):.0f} p95={q(.95):.0f} p99={q(.99):.0f} max={t[-1]:.0f}")
per=collections.defaultdict(list)
for r in rows: per[r[0]].append(r[1])
print("per scenario non-2xx:", {k:sum(1 for c in v if not c.startswith("2")) for k,v in sorted(per.items())})
PY
