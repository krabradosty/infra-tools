import shutil
import subprocess
from pathlib import Path

gomod = Path('go.mod').read_text().splitlines()
for line, pkg in enumerate(gomod[6:31] + gomod[34:86]):
    print(line, pkg)
    package = pkg.strip('// indirect').strip().split(' ', 1)[0]
    tmp = Path('.temp')
    subprocess.run(f'./save-go-license.sh ".temp" "{package}"', shell=True)
    shutil.rmtree(tmp)
