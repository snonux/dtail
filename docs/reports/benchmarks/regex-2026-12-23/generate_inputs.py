import random,json
random.seed(2)
N=100*1000*1000
def w(path,f):
    n=0
    with open(path,'w',encoding='utf-8') as o:
        while n<N:
            s=''.join(f() for _ in range(500)); n+=len(s.encode()); o.write(s)
lv=['INFO']*80+['DEBUG']*15+['WARN']*4+['ERROR']
R=random
w('/tmp/rep/json.log',lambda:json.dumps({"ts":"2024-07-%02dT%02d:%02d:%02dZ"%(R.randrange(1,29),R.randrange(24),R.randrange(60),R.randrange(60)),"level":R.choice(lv),"service":"api-%d"%R.randrange(40),"trace":"%032x"%R.getrandbits(128),"path":"/v1/users/%d/orders"%R.randrange(99999),"status":R.choice([200]*95+[404,500,502,503,301]),"duration_ms":R.randrange(4000),"msg":"request completed"})+'\n')
words=['соединение','установлено','запрос','ошибка','接続','エラー','готово','пользователь','データベース','ok']
w('/tmp/rep/unicode.log',lambda:'2024-07-01 %s %s\n'%(R.choice(lv),' '.join(R.choice(words) for _ in range(8))))
al='abcdefghij klmnop qrstuv 0123456789'
blob=''.join(R.choice(al) for _ in range(200000))
def lng():
    a=R.randrange(190000); return R.choice(lv)+' '+blob[a:a+8000]+' end %d ms\n'%R.randrange(99)
w('/tmp/rep/long.log',lng)
w('/tmp/rep/short.log',lambda:'%s %d\n'%(R.choice(lv),R.randrange(100000)))
w('/tmp/rep/stats.log',lambda:'INFO|0626-140021|1|stats.go:56|%d|%d|1|0.01|1h0m0s|MAPREDUCE:STATS|hostname=host%d|currentConnections=1|lifetimeConnections=%d\n'%(R.randrange(16),R.randrange(99),R.randrange(50),R.randrange(9999)))
