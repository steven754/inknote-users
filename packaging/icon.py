from PIL import Image,ImageDraw
from pathlib import Path
import math
im=Image.new('RGBA',(512,512))
d=ImageDraw.Draw(im)
for y in range(512):
 t=y/512
 d.line((0,y,511,y),(int(109-46*t),int(134-55*t),int(250-39*t),255))
mask=Image.new("L",im.size)
ImageDraw.Draw(mask).rounded_rectangle((0,0,511,511),126,255)
im.putalpha(mask)
d.rounded_rectangle((118,84,389,425),35,'#ffffff')
d.polygon([(288,82),(362,82),(362,262),(325,230),(288,262)],'#ffba6a')
for w,y in [(84,168),(105,224),(159,316),(123,367)]:
 d.rounded_rectangle((162,y,162+w,y+17),9,'#7961e9')
for size,p in [(256,'web/public/logo.png'),(64,'packaging/inknote-users/ICON.PNG'),(256,'packaging/inknote-users/ICON_256.PNG'),(256,'packaging/inknote-users/app/ui/images/icon_256.png'),(64,'packaging/inknote-users/app/ui/images/icon_64.png')]:
 Path(p).parent.mkdir(parents=True,exist_ok=True)
 im.resize((size,size),Image.Resampling.LANCZOS).save(p)
