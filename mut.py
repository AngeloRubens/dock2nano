import subprocess,sys
C="internal/carry/carry.go";K="cmd/carrycopy.go";I="internal/docker/imagefiles.go"
M=[
("chmod of the file",C,"if hostErr = root.Chmod(tmp, mode); hostErr != nil {","if hostErr = nil; hostErr != nil {"),
("chmod of a directory",C,"return root.Chmod(dir, 0755)","return nil"),
("hard link to a file already there",C,"regular[name] = target","_ = target"),
("safeParent for directories",C,"if err != nil || !safeParent(root, target) {","if err != nil {"),
("safeParent for files",C,"if !safeParent(root, filepath.Dir(f.target)) {","if false {"),
("NotCarried inside a destination",C,"if trace.NotCarried(p) {\n\t\t\tother++","if false {\n\t\t\tother++"),
("Mounted inside a destination",C,"if c.Mounted != nil && c.Mounted(p) != \"\" {","if false {"),
("Excluded inside a destination",C,"if c.Excluded != nil {\n\t\t\tif why := c.Excluded(p); why != \"\" {\n\t\t\t\texcluded","if false {\n\t\t\tif why := c.Excluded(p); why != \"\" {\n\t\t\t\texcluded"),
("service deadline in readContext",C,"if c.deadline.Before(end) {","if false {"),
("cancelled run in copy",C,"switch {\n\tcase ctx.Err() != nil:\n\t\treturn res, ctx.Err()\n\tcase hostErr","switch {\n\tcase hostErr"),
("host error told from image error",C,"if copyErr != nil && src.err != nil && errors.Is(copyErr, src.err) {","if copyErr != nil {"),
("timeout of a copy",C,"case cctx.Err() != nil:\n\t\tres.Present = 0","case false:\n\t\tres.Present = 0"),
("unclean link text",C,"path.Clean(h.Linkname) != h.Linkname || ",""),
("cache of directories",C,"if q != p && c.dirs[q] {","if false {"),
("each named file has its own time",C,"nctx, ncancel := c.readContext(ctx)","nctx, ncancel := context.WithCancel(cctx)"),
("error text of fn is not not-found",I,"if fnErr != nil {","if false {"),
("hub package whole",K,"if si.HubWhole {","if false {"),
("holds JAVA_HOME",K," || why == jvmswap.HoldsJavaHome",""),
("helper container closed at the end",K,"\t\ta.closeFiles(rs, s.Name, image, reader)\n\t\tadd(plan.Note, key, \"files made","\t\tadd(plan.Note, key, \"files made"),
("helper container closed on error",K,"\t\t\t\ta.closeFiles(rs, s.Name, image, reader)\n\t\t\t\treturn nil, fmt","\t\t\t\treturn nil, fmt"),
("value of a FROM argument given by the user",K,"if v, given := in.Args[name]; given {","if v, given := in.Args[name]; false && given {"),
("pivot of --parents",K,'if before, _, found := strings.Cut(src, "/./"); found {','if before, _, found := strings.Cut(src, "/./"); false && found {'),
("ENV set twice or later is unknown",K,"if sets > 1 || later || c.image == nil {","if c.image == nil {"),
("tmpfs volume type",K,'v.Type != "bind" && v.Type != "tmpfs"','v.Type != "bind"'),
("cap of the listed files",K,"if i < maxCarryListed {","if true {"),
("cap of the listed reasons",K,"if len(why) > maxCarryListed {","if false {"),
]
for n,f,a,b in M:
    s=open(f).read()
    if s.count(a)!=1: print("MUT BADPATTERN",s.count(a),n);continue
    open(f,"w").write(s.replace(a,b))
    r=subprocess.run(["go","test","-vet=off","./cmd","./internal/carry","./internal/docker"],capture_output=True,text=True)
    open(f,"w").write(s)
    o=r.stdout+r.stderr
    fails=sorted({l.split()[2] for l in o.splitlines() if l.startswith("--- FAIL")})
    st="SURVIVED" if r.returncode==0 else ("NOBUILD" if "build failed" in o else "KILLED")
    print("MUT",st,n,fails[:3],(o[:300] if st=="NOBUILD" else ""),flush=True)
