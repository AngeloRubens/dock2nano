import re,sys
hit={}
for l in open(sys.argv[1]):
    m=re.match(r'(.*):(\d+)\.\d+,(\d+)\.\d+ \d+ (\d+)',l)
    if not m: continue
    k=(m[1],int(m[2]),int(m[3])); hit[k]=hit.get(k,0)+int(m[4])
for k in sorted(hit):
    if not hit[k]: print('%s:%d-%d'%(k[0].split('dock2nano/')[1],k[1],k[2]))
