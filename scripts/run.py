#!/usr/bin/env python3
import json,os,pathlib,subprocess,sys
root=pathlib.Path(__file__).resolve().parent.parent
env=os.environ.copy();env.update(json.loads((root/'.runtime/config.json').read_text()))
cmd=[str(root/'.dev-tools/go/bin/go')]
mode=sys.argv[1] if len(sys.argv)>1 else 'server'
cmd+=['test','./...'] if mode=='test' else ['run','./cmd/server']
raise SystemExit(subprocess.call(cmd,cwd=root/'backend',env=env))
