import argparse, collections, json, os, zipfile
from pathlib import Path
import yaml

FIELDS={'igdb':('igdb_id','igdb_id'),'screenscraper':('screenscraper_id','ss_id'),
        'launchbox':('database_id','launchbox_id'),'hasheous':('hasheous_id','hasheous_id')}
REFS={'igdb_id':'igdb_id','thegamesdb_id':'tgdb_id'}
MAX=8<<20

def read_card(path):
    loose=path/'game.yaml'
    archive=path/'metadata.zip'
    if loose.is_file():
        file=loose
        data=loose.read_bytes()
    else:
        file=archive
        with zipfile.ZipFile(file) as z:
            member=z.getinfo('game.yaml')
            if member.file_size>MAX: raise ValueError('oversized game document')
            data=z.read(member)
    if len(data)>MAX: raise ValueError('oversized game document')
    value=yaml.load(data,Loader=yaml.CSafeLoader)
    if not isinstance(value,dict): raise ValueError('invalid game document')
    return value

def ident(v):
    if isinstance(v,int) and not isinstance(v,bool) and v>0: return v
    if isinstance(v,str) and v.isascii() and v.isdecimal() and 0<int(v)<1<<63: return int(v)
    return None

def claims(d):
    sources=d.get('sources') or {}
    for s,(key,field) in FIELDS.items():
        for row in (sources.get(s) or {}).get('matches') or ():
            if (v:=ident(row.get(key))): yield field,v,0
            if s=='hasheous':
                for rk,rf in REFS.items():
                    if (v:=ident(row.get(rk))): yield rf,v,1

def scan(base):
    output={}; errors=[]; total=0; per_platform={}
    for platform in sorted((base/'platforms').iterdir()):
        if platform.name.startswith(('.','_')) or not platform.is_dir() or platform.is_symlink(): continue
        refs=collections.defaultdict(lambda:[set(),set()])
        cards=0
        for folder, dirs, files in os.walk(platform,followlinks=False):
            path = Path(folder)
            dirs[:] = [d for d in dirs if not d.startswith('.') and
                       (path == platform or not d.startswith('_'))]
            if 'game.yaml' not in files and 'metadata.zip' not in files:
                if path.name.startswith('_'):
                    dirs.clear()
                continue
            dirs.clear()
            try:
                d=read_card(path)
                if not d.get('title'): raise ValueError('no game title')
                card=path.relative_to(base).as_posix()
                for f,v,kind in claims(d):
                    refs[f,v][kind].add(card)
                cards+=1
            except Exception as e:
                errors.append({'card':path.relative_to(base).as_posix(),'error':type(e).__name__+': '+str(e)[:160]})
        total+=cards
        keys=[]
        for (field,v),(direct,derived) in sorted(refs.items()):
            if len(direct|derived)<2: continue
            keys.append({'field':field,'id':v,'direct':sorted(direct),'derived':sorted(derived),
                         'owner':next(iter(direct)) if len(direct)==1 else None})
        if keys: output[platform.name]=keys
        per_platform[platform.name]=[cards,len(keys)]
        if keys or len(per_platform)%15==0:
            print(platform.name,cards,len(keys),flush=True)
    data={'schema_version':1,'cards':total,'platforms':per_platform,'collisions':output,'errors':errors}
    return data


def main():
    parser = argparse.ArgumentParser(description="Index cross-card provider ID ownership for RomM imports")
    parser.add_argument("--data-root", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    result = scan(args.data_root.resolve(strict=True))
    with args.out.open("x", encoding="utf-8") as stream:
        json.dump(result, stream, ensure_ascii=False, separators=(",", ":"))
    print(f"{result['cards']} cards, {len(result['platforms'])} platforms, "
          f"{sum(map(len, result['collisions'].values()))} cross-card keys, {len(result['errors'])} read errors")


if __name__ == "__main__":
    main()
