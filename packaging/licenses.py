import pathlib, subprocess,json,re
from pathlib import Path
out=[]
def append(name,folder,license=''):
  if not folder.is_dir():return
  candidates=[f for f in folder.iterdir() if f.is_file() and f.name.lower() in ('license','license.txt','license.md','copying','license-mit','license-mit.txt','notice')]
  if not candidates and not license:print('No license text',name)
  out.append((name+' '+str(license)).rstrip()+'\n'+'\n'.join(f.read_text(errors='replace') for f in sorted(candidates)))
for loc,meta in json.load(open('package-lock.json'))['packages'].items():
 if loc and not meta.get('dev'):append(loc+'@'+meta.get('version',''),Path(loc),meta.get('license',''))
mods=subprocess.check_output(['go','list','-deps','-f','{{if .Module}}{{.Module.Path}} {{.Module.Version}} {{.Module.Dir}}{{end}}','./server'],text=True)
for l in sorted(set(mods.splitlines())):
 if l and not l.startswith('inknote-users '):
  m,v,d=l.split(' ',2)
  append(m+' '+v,Path(d))
append('Go',Path(subprocess.check_output(['go','env','GOROOT'],text=True).strip()))
Path('THIRD_PARTY.txt').write_text('\n\n'.join(out))
