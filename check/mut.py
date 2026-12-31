import subprocess
G='internal/gen/gen.go';N='internal/spec/nodelaunchers/nodelaunchers.go';T='internal/trace/launcher.go';I='internal/spec/inits/inits.go';H='internal/hub/programs.go';D='internal/spec/dotnet/dotnet.go';S='internal/spec/supervisors/supervisors.go'
M=[
('baseline',[]),
('interpreter tcsh added',[(T,'name == "nodejs" ||','name == "nodejs" || name == "tcsh" ||')]),
('interpreter nodejs lost',[(T,'name == "nodejs" ||','')]),
('passed over order swapped',[(G,'\tlauncherPassedOver.ReportPassedOver(subject(s, obs), g)\n\tinitPassedOver.ReportPassedOver(subject(s, obs), g)\n','\tinitPassedOver.ReportPassedOver(subject(s, obs), g)\n\tlauncherPassedOver.ReportPassedOver(subject(s, obs), g)\n')]),
('init does not count as supervisor',[(G,'\t\tsupervisor = true\n','\t\t_ = supervisor\n')]),
('report always false',[('internal/gen/cards.go','return len(g.plan.Report) > n','return len(g.plan.Report) < n')]),
('hub beside not counted',[('internal/gen/hub.go','listed(spec.DistinctCounted(beside))','spec.Listed(beside)')]),
('mksh lost in runsThroughShell',[(N,'"ksh", "mksh", "busybox"','"ksh", "busybox"')]),
('cappedJoin limit',[(N,'if len(names) <= spec.MaxListed','if len(names) <= 2*spec.MaxListed')]),
('jspawnhelper not skipped',[(N,'(l == "java" || l == "jspawnhelper")','l == "java"')]),
('dotnet nil guard',[(D,'s.Obs == nil || ','')]),
('init passed over nil guard',[(I,'\tif obs == nil {\n\t\treturn\n\t}\n\tfor','\tfor')]),
('children nil guard',[(N,'obs == nil || len(obs.ChildLaunchers)','len(obs.ChildLaunchers)')]),
('run-s suffix lost',[(S,' || name == "run-s"','')]),
('run-p suffix lost',[(S,' || name == "run-p"','')]),
('row keeps the case of the program',[(H,'Row{Program: name,','Row{Program: program,')]),
('row lookup case sensitive',[(H,'name := strings.ToLower(program)','name := strings.TrimSpace(program)')]),
('Start without StartArgs condition',[(H,'len(r.StartArgs) == 0 && r.StartCommand == ""','r.StartCommand == ""')]),
('Config of a row without settings',[(H,'if len(r.Settings) == 0 {','if r.Settings == nil && r.Program == "" {')]),
]
for name,edits in M:
    for f,a,b in edits:
        t=open(f).read(); assert t.count(a)==1,(name,t.count(a)); open(f,'w').write(t.replace(a,b))
    p=subprocess.run('go test ./internal/... ./cmd/... 2>&1',shell=True,capture_output=True,text=True)
    fails=[l for l in p.stdout.splitlines() if l.startswith('--- FAIL') or 'build failed' in l or l.startswith('panic:')]
    print('MUT',name,'=>','SURVIVED' if p.returncode==0 else 'killed',fails[:4],flush=True)
    subprocess.run(['git','checkout','-q','--','internal','cmd'],check=True)
