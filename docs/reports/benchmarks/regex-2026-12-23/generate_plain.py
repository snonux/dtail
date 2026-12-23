import random
random.seed(1)
lv=['INFO']*80+['DEBUG']*15+['WARN']*4+['ERROR']
msgs=['Request processed successfully for user%d in %dms','Loading configuration section %d attempt %d','Connection established to backend%d port %d','Cache lookup key session:%d took %d us','Scheduled job %d finished with exit status %d']
with open('/tmp/big.log','w') as f:
    n=0;i=0
    while n<500_000_000:
        i+=1
        b=[]
        for _ in range(2000):
            l=random.choice(lv)
            m=random.choice(msgs)%(random.randrange(100000),random.randrange(5000))
            if l=='ERROR' and random.random()<.2: m='Failed to connect to database db%d: timeout after %d ms'%(random.randrange(50),random.randrange(5000))
            b.append('2024-%02d-%02d %02d:%02d:%02d.%03d|%s|srv%03d|10.%d.%d.%d|worker-%d|%s\n'%(random.randrange(1,13),random.randrange(1,29),random.randrange(24),random.randrange(60),random.randrange(60),random.randrange(1000),l,random.randrange(300),random.randrange(256),random.randrange(256),random.randrange(256),random.randrange(64),m))
        s=''.join(b);n+=len(s);f.write(s)
