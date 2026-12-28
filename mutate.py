# apply one mutation at a time to the moved code and see whether the golden files notice it
import subprocess, pathlib
G='internal/spec/gunicorn/gunicorn.go'; C='internal/spec/gunicorn/conf.go'; P='internal/spec/pyserver/pyserver.go'; U='internal/spec/uvicorn/uvicorn.go'; D='internal/spec/django/django.go'
M=[
 (G,'if hasEnvValue(env, "GUNICORN_CMD_ARGS")','if false'),
 (G,'name := uvicornEnvName(env); name != ""','name := uvicornEnvName(env); false && name != ""'),
 (G,'dir != "" && !sameDir(dir, cwd)','dir != "" && !sameDir(dir, cwd) && false'),
 (G,'port != strconv.Itoa(n)','false'),
 (G,'n > 65535 || port','n > 1<<30 || port'),
 (G,'n < 1 || n > 65535 || port','n < 0 || n > 65535 || port'),
 (G,'adv.Reason += "; WEB_CONCURRENCY','adv.Reason += "" + "; web_concurrency'),
 (G,'if len(adv.Command) == 0 || adv.Withheld {','if adv.Withheld {'),
 (G,'if conf == "" {\n','if conf == "" && cwd != "" {\n'),
 (G,'case data != nil:','case false:'),
 (G,'case confArg != "":','case confArg == "\\x00":'),
 (G,'!strings.Contains(conf, ":") && ','' ),
 (G,' && !strings.Contains(conf, "$")',''),
 (G,'if chdir == "" {\n\t\t\t\t\tchdir','if false {\n\t\t\t\t\tchdir'),
 (G,'if app == "" {\n\t\t\t\t\tapp','if false {\n\t\t\t\t\tapp'),
 (G,'err != nil || len(data) <= maxReadFile','err != nil || len(data) <= maxReadFile+1'),
 (G,'return []byte{}, false\n\t\t}\n\t\tdefer f.Close','return nil, false\n\t\t}\n\t\tdefer f.Close'),
 (G,'return "a unix socket"','return "a socket"'),
 (G,'return "a file descriptor"','return "a descriptor"'),
 (G,'return "a path"','return "a file"'),
 (C,'mark("a NUL byte in the file")','_ = 0'),
 (U,'if workersAt >= 0 {','if workersAt > 1<<20 {'),
 (U,'if lastWorkers > 1 {','if lastWorkers >= 1 {'),
 (D,'if a == "--" {','if a == "---" {'),
 (P,'case a == "-W" || a == "-X":','case a == "-W":'),
 (P,'if s := known(mod); s != "" && s != "django" {','if s := known(mod); s != "" {'),
 (P,'return a[:2] + "..."','return a[:2]'),
 (P,'Entry:    spec.EntryPolicy{Stay: mode.EntrypointsStay, Replace: mode.Entrypoints},','Entry:    spec.EntryPolicy{Replace: mode.Entrypoints},'),
 (P,'if adv.Withheld {\n\t\tp.Skipped = trace.WithheldWith(adv.Unknown)\n\t}\n\treturn p','return p'),
]
def run(args):
    return subprocess.run(['go','test','-count=1']+args,capture_output=True,text=True)
for i,(f,a,b) in enumerate(M):
    p=pathlib.Path(f); src=p.read_text()
    if src.count(a)<1: print(i,'NOMATCH',f,repr(a)); continue
    p.write_text(src.replace(a,b,1))
    gold=run(['-run','Snapshot','./cmd','./internal/gen'])
    out=gold.stdout+gold.stderr
    build='build failed' in out or 'setup failed' in out
    res='BUILD' if build else ('golden-killed' if gold.returncode else 'golden-SURVIVED')
    if res=='golden-SURVIVED':
        full=run(['-skip','ZZ|Fuzz','./cmd','./internal/gen','./internal/spec/...','./internal/trace'])
        res+=' / all-tests-'+('killed' if full.returncode else 'SURVIVED')
    print(i,res,f,repr(a),'->',repr(b),flush=True)
    p.write_text(src)
