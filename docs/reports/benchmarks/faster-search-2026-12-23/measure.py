import subprocess,time,os,resource,statistics as st,hashlib,csv,sys,re
C="--cfg none --plain --noColor --logger stdout --logLevel error".split()
D='/tmp/rep/'
out=csv.writer(open('/tmp/m/results-%s.csv'%sys.argv[1],'w'))
out.writerow('group,case,variant,round,elapsed_s,cpu_s,lines,sha256,rc'.split(','))
def run(cmd,env=None):
    of='/tmp/m/o.%s'%sys.argv[1]
    with open(of,'wb') as o:
        t=time.perf_counter(); p=subprocess.Popen(cmd,stdout=o,stderr=subprocess.DEVNULL,stdin=subprocess.DEVNULL,env=env); _,s,ru=os.wait4(p.pid,0); e=time.perf_counter()-t
    d=open(of,'rb').read()
    return e,ru.ru_utime+ru.ru_stime,ru.ru_maxrss,d.count(b'\n'),hashlib.sha256(d).hexdigest(),os.waitstatus_to_exitcode(s)
def case(group,name,fns,rounds):
    vs=list(fns); r={v:[] for v in vs}
    for v in vs: fns[v]() if rounds>3 else None
    for i in range(rounds):
        for v in (vs if i%2==0 else vs[::-1]):
            x=fns[v](); r[v].append(x); out.writerow([group,name,v,i+1,*('%.4f'%y if isinstance(y,float) else y for y in (*x[:2],*x[3:]))])
    m={v:st.median(x[0] for x in r[v]) for v in vs}; hs={x[4] for v in vs for x in r[v]}; rcs={(v,x[5]) for v in vs for x in r[v] if x[5]}
    print(f'{group}|{name}|'+'|'.join(f'{v} {m[v]:.3f} [{min(x[0] for x in r[v]):.3f}-{max(x[0] for x in r[v]):.3f}] cpu {st.median(x[1] for x in r[v]):.2f} rss {st.median(x[2] for x in r[v])//1024}M' for v in vs)+f'|{m["before"]/m["after"]:.2f}x|lines {r["after"][0][3]}|same={len(hs)==1}|{rcs}',flush=True)
def grep(pat,f):
    ge=dict(os.environ,LC_ALL='C.UTF-8'); o='-E'; g=pat
    if pat.startswith('(?i)'): o='-Ei'; g=pat[4:]
    return lambda: run(['/usr/bin/grep','-a',o,'--',g.replace(r'\d','[0-9]'),D+f],ge)
def dg(v,pat,f,*x): return lambda: run([f'/tmp/m/{v}/dgrep',*C,*x,'--regex',pat,'--files',D+f])
def ba(pat,f,*x,g=False):
    m={'before':dg('before',pat,f,*x),'after':dg('after',pat,f,*x)}
    if g: m['grep']=grep(pat,f)
    return m
SV=['ERROR|WARN','timeout|refused|reset','(?i)failed','[0-9]+ ms$','[a-z]+:4242 ','[0-9]{5}x[0-9]',r'\b10\.\d+\.\d+\.7\b']
FA=['ERROR','zzzNOTTHERE','INFO','ERROR.*database','user99[0-9]+ in','^2024-12-28 23:59',r'\|10\.99\.[0-9]+\.7\|']
part=sys.argv[1]
if part=='a':
    for p in SV: case('patterns',p,ba(p,'plain.log',g=True),5)
if part=='b':
    for p in FA: case('patterns',p,ba(p,'plain.log',g=True),9)
if part=='c':
    case('inputs','json: "status": 5\\d\\d|"level": "ERROR"',ba(r'"status": 5\d\d|"level": "ERROR"','json.log',g=True),5)
    case('inputs','unicode: (?i)ОШИБКА|エラー$',ba('(?i)ОШИБКА|エラー$','unicode.log',g=True),5)
    case('inputs','long 8KB lines: [0-9]+ ms$',ba('[0-9]+ ms$','long.log',g=True),5)
    case('inputs','short 11B lines: 77|99$',ba('77|99$','short.log',g=True),5)
    case('inputs','gzip: ERROR|WARN',ba('ERROR|WARN','plain.log.gz'),5)
    case('options','--invert INFO|DEBUG',ba('INFO|DEBUG','plain.log','--invert'),5)
    case('options','--before 2 --after 2 [0-9]+ ms$',ba('[0-9]+ ms$','plain.log','--before','2','--after','2'),5)
    case('options','--max 100 (?i)failed',ba('(?i)failed','plain.log','--max','100'),5)
U=dict(os.environ,DTAIL_INTEGRATION_TEST_RUN_MODE='yes',DTAIL_AUTH_KEY_PATH='/tmp/rep/id_rsa')
PORT={'before':'2301','after':'2302'}
def spid(v):
    for p in os.listdir('/proc'):
        if p.isdigit():
            try:
                if open(f'/proc/{p}/cmdline').read().startswith(f'/tmp/m/{v}/dserver'): return p
            except OSError: pass
def scpu(v):
    f=open(f'/proc/{SP[v]}/stat').read().rsplit(')',1)[1].split(); return (int(f[11])+int(f[12]))/100
def rargs(v): return ['--trustAllHosts','--servers','127.0.0.1:'+PORT[v]]
def ssh(tool,v,*x):
    def f():
        c=scpu(v); r=run([f'/tmp/m/{v}/{tool}',*C,*rargs(v),*x],U); time.sleep(.05); return (r[0],r[1]+scpu(v)-c,*r[2:])
    return f
def conc(v,pat,n=4):
    def f():
        c=scpu(v); t=time.perf_counter()
        ps=[subprocess.Popen([f'/tmp/m/{v}/dgrep',*C,*rargs(v),'--regex',pat,'--files',D+'plain.log'],stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,env=U) for _ in range(n)]
        import threading
        o=[None]*n
        th=[threading.Thread(target=lambda i=i:o.__setitem__(i,ps[i].communicate()[0])) for i in range(n)]; [x.start() for x in th]; [x.join() for x in th]
        e=time.perf_counter()-t; time.sleep(.05)
        return e,scpu(v)-c,0,o[0].count(b'\n'),'/'.join(sorted({hashlib.sha256(x).hexdigest() for x in o})),max(p.returncode for p in ps)
    return f
def follow(v,pat):
    def fn():
        f='/tmp/m/follow.%s'%v; open(f,'w').close()
        p=subprocess.Popen([f'/tmp/m/{v}/dtail',*C,'--no-interactive','--shutdownAfter','60','--regex',pat,'--files',f],stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,stdin=subprocess.DEVNULL)
        time.sleep(.7)
        with open(f,'ab') as o: o.write(B+b'ERROR|FAILED WARN ENDMARK\n')
        t=time.perf_counter(); h=hashlib.sha256(); n=0
        for l in p.stdout:
            h.update(l); n+=1
            if b'ENDMARK' in l: break
        e=time.perf_counter()-t; p.terminate(); _,s,ru=os.wait4(p.pid,0); return e,ru.ru_utime+ru.ru_stime,0,n,h.hexdigest(),0
    return fn
def both(f,*a): return {v:f(v,*a) for v in('before','after')}
if part=='e':
    F='/tmp/big.log'
    for p in FA: case('fast500MB',p,{**{v:(lambda v=v:run([f'/tmp/m/{v}/dgrep',*C,'--regex',p,'--files',F])) for v in('before','after')}},9)
    case('fast500MB','dcat whole file',{v:(lambda v=v:run([f'/tmp/m/{v}/dcat',*C,'--files',F])) for v in('before','after')},9)
if part in('d',):
    SP={v:spid(v) for v in PORT}
    for p in ['ERROR|WARN','(?i)failed','[0-9]+ ms$','ERROR','INFO']: case('ssh dgrep',p,{v:ssh('dgrep',v,'--regex',p,'--files',D+'plain.log') for v in PORT},5)
    case('ssh 4 clients','ERROR|WARN',both(conc,'ERROR|WARN'),5)
    Q='from STATS select count($line),hostname group by hostname order by hostname'
    case('ssh dmap','STATS',{v:ssh('dmap',v,'--no-interactive','--files',D+'stats.log','--query',Q) for v in PORT},7)
if part=='f':
    B=open(D+'plain.log','rb').read(50_000_000); B=B[:B.rindex(b'\n')+1]
    for p in ['ERROR|WARN','(?i)failed','ERROR']: case('dtail follow 50MB',p,both(follow,p),5)
    Q='from STATS select count($line),hostname group by hostname order by hostname'
    case('dmap','STATS table',{v:(lambda v=v:run([f'/tmp/m/{v}/dmap',*C,'--no-interactive','--files',D+'stats.log','--query',Q])) for v in PORT},9)
if part=='g':
    Q='from STATS select count($line),hostname group by hostname order by hostname'
    # app.log: one line in 100 belongs to the queried table
    if not os.path.exists('/tmp/m/app.log'):
        a=open(D+'plain.log','rb').read().splitlines(True); b=open(D+'stats.log','rb').read(3_000_000).splitlines(True)
        with open('/tmp/m/app.log','wb') as o:
            for i,l in enumerate(a):
                o.write(l)
                if i%100==0: o.write(b[i//100%(len(b)-1)])
    case('dmap','1% table lines',{v:(lambda v=v:run([f'/tmp/m/{v}/dmap',*C,'--no-interactive','--files','/tmp/m/app.log','--query',Q])) for v in PORT},15)
    case('dmap','STATS table (all lines)',{v:(lambda v=v:run([f'/tmp/m/{v}/dmap',*C,'--no-interactive','--files',D+'stats.log','--query',Q])) for v in PORT},21)
    SP={v:spid(v) for v in PORT}
    os.chmod('/tmp/m/app.log',0o644)
    case('ssh dmap','1% table lines',{v:ssh('dmap',v,'--no-interactive','--files','/tmp/m/app.log','--query',Q) for v in PORT},15)
if part=='x':
    for p,x in [('ERROR|WARN','--before 2 --after 2'),('[0-9]+ ms$','--before 2 --after 2'),('ERROR','--before 5'),('ERROR','--after 5'),('(?i)failed','--after 3'),('ERROR','--max 5000'),('zzzNOTTHERE','--before 100 --after 100'),('INFO','--before 1 --after 1'),('INFO','--max 700000')]:
        case('context',p+' '+x,ba(p,'plain.log',*x.split()),7)
    case('context','500 MB: ERROR --before 2 --after 2',{v:(lambda v=v:run([f'/tmp/m4/{v}/dgrep',*C,'--before','2','--after','2','--regex','ERROR','--files','/tmp/big.log'])) for v in PORT},7)
if part=='y':
    for v in PORT: pass
    case('context','INFO --before 1 --after 1',ba('INFO','plain.log','--before','1','--after','1'),25)
    case('context','INFO --before 1',ba('INFO','plain.log','--before','1'),15)
