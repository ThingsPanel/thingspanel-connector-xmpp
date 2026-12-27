"""Collect module license files, without exposing local machine paths."""
import hashlib,json,os,pathlib,re,shutil,sys
repo,out,modfile=map(pathlib.Path,sys.argv[1:])
raw=modfile.read_text()
dec=json.JSONDecoder()
modules=[]
while raw.strip():
    raw=raw.lstrip(); m,i=dec.raw_decode(raw); modules.append(m); raw=raw[i:]
inventory={}
local_only=os.getenv("TP_LOCAL_UNSIGNED_INTERNAL_PREVIEW")=="1" and not os.getenv("GITHUB_ACTIONS")
def collect(base,dest,key):
    if not base.is_dir():raise ValueError('module source directory missing: '+key)
    files=[p for p in base.iterdir() if p.is_file() and not p.is_symlink() and re.match(r'^(license|notice|copying|copyright|licence)(?:$|[._-])',p.name,re.I)]
    if not any(re.match(r'^(license|copying|licence)',p.name,re.I) and not re.search(r'[-_.]status(?:[._-]|$)',p.name,re.I) for p in files):
        if key == 'github.com/thingspanel/device-connector-sdk-go@v1.1.0':
            notice=repo/'ci/SDK-DISTRIBUTION-NOTICE.md'
            if not notice.is_file(): raise ValueError('scope notice missing')
            dest.mkdir(parents=True,exist_ok=True);shutil.copyfile(notice,dest/notice.name)
            inventory[key]={'distribution_scope_notice_sha256':hashlib.sha256(notice.read_bytes()).hexdigest(),'upstream_license':'not declared; no relicensing implied'}
            return
        if not local_only: raise ValueError('no license in module: '+key)
        inventory[key]={'release_gate':'MISSING_LICENSE; internal technical preview only; no distribution'}
        for p in files:
            dest.mkdir(parents=True,exist_ok=True);shutil.copyfile(p,dest/p.name)
        return
    dest.mkdir(parents=True,exist_ok=True)
    inventory[key]={p.name:hashlib.sha256(p.read_bytes()).hexdigest() for p in sorted(files)}
    for p in files:shutil.copyfile(p,dest/p.name)
for m in modules:
    if m.get('Main'):
        collect(repo,out/'source','source')
        continue
    if m.get('Replace'): raise ValueError('local/replaced module needs explicit reviewed license provenance: '+m['Path'])
    key=m['Path']+'@'+m['Version']
    if not re.fullmatch(r'[a-zA-Z0-9._/@+~-]+',key) or '..' in key.split('/'):raise ValueError('invalid module name')
    collect(pathlib.Path(m.get('Dir','')),out/'deps'/key,key)
print(json.dumps(inventory,indent=2,sort_keys=True))
