import importlib.util
from pathlib import Path
import subprocess
import tempfile
import unittest

spec=importlib.util.spec_from_file_location('release_flow',Path(__file__).with_name('release_flow.py'))
f=importlib.util.module_from_spec(spec);spec.loader.exec_module(f)
A='a'*40;B='b'*40
CONFIG={'epoch':A,'base_version':'3.1.0','base_code':4}

class ReleaseRules(unittest.TestCase):
 def test_first_delivery_and_same_head_replay(self):
  self.assertEqual(f.version_for(CONFIG,[A,B]),{'name':'3.1.1','code':5})
  self.assertEqual(f.version_for(CONFIG,[A,B,'c'*40]),{'name':'3.1.2','code':6})
  self.assertEqual(f.version_for(CONFIG,[A,B]),f.version_for(CONFIG,[A,B]))
 def test_epoch_graph_and_overflow_fail(self):
  for graph in [[],[B],[A]]:
   with self.assertRaises(ValueError):f.version_for(CONFIG,graph)
  with self.assertRaises(ValueError):f.version_for({**CONFIG,'base_code':2100000000},[A,B])
 def test_merge_counts_one_delivery(self):
  with tempfile.TemporaryDirectory() as d:
   def git(*args):return subprocess.check_output(['git','-C',d,*args],text=True).strip()
   git('init','-q','-b','main');git('config','user.name','Test');git('config','user.email','test@example.invalid')
   git('commit','--allow-empty','-qm','base');epoch=git('rev-parse','HEAD');git('checkout','-qb','construction')
   git('commit','--allow-empty','-qm','one');git('commit','--allow-empty','-qm','two');git('checkout','-q','main');git('merge','--no-ff','-qm','delivery','construction')
   graph=git('rev-list','--first-parent','--reverse','HEAD').splitlines()
   self.assertEqual(f.version_for({**CONFIG,'epoch':epoch},graph),{'name':'3.1.1','code':5})
 def event(self):return {'repository':{'full_name':f.REPOSITORY},'workflow_run':{'head_sha':B,'head_branch':'main','event':'push','head_repository':{'full_name':f.REPOSITORY},'name':'CI','conclusion':'success'}}
 def test_only_trusted_current_main_event(self):
  e=self.event();self.assertEqual(f.trusted_target(e,'workflow_run',f.REPOSITORY,'refs/heads/main',B),B)
  for key,value in [('head_sha',A),('head_branch','dev'),('event','pull_request'),('head_repository',{'full_name':'fork/repo'}),('name','other'),('conclusion','failure')]:
   bad=self.event();bad['workflow_run'][key]=value
   with self.assertRaises(ValueError):f.trusted_target(bad,'workflow_run',f.REPOSITORY,'refs/heads/main',B)
  with self.assertRaises(ValueError):f.trusted_target(e,'pull_request',f.REPOSITORY,'refs/heads/main',B)
 def test_dispatch_keeps_same_current_head_rule(self):
  e={'repository':{'full_name':f.REPOSITORY},'inputs':{'sha':B}}
  self.assertEqual(f.trusted_target(e,'workflow_dispatch',f.REPOSITORY,'refs/heads/main',B),B)
  for ref,head in [('refs/heads/dev',B),('refs/heads/main',A)]:
   with self.assertRaises(ValueError):f.trusted_target(e,'workflow_dispatch',f.REPOSITORY,ref,head)
 def runs(self):return [dict(id=i+1,run_attempt=1,path=p,event='push',head_branch='main',head_sha=B,head_repository={'full_name':f.REPOSITORY},status='completed',conclusion='success') for i,p in enumerate(sorted(f.WORKFLOWS))]
 def test_every_latest_exact_main_signal_is_required(self):
  runs=self.runs();self.assertTrue(f.gate_ready(runs,B,f.REPOSITORY))
  self.assertFalse(f.gate_ready(runs[:-1],B,f.REPOSITORY))
  for outcome in ['failure','cancelled','skipped','neutral',None]:
   bad=[{**r} for r in runs];bad[0]['conclusion']=outcome;self.assertFalse(f.gate_ready(bad,B,f.REPOSITORY))
  for key,value in [('head_sha',A),('head_branch','dev'),('event','pull_request'),('head_repository',{'full_name':'fork/repo'}),('status','in_progress')]:
   bad=[{**r} for r in runs];bad[0][key]=value;self.assertFalse(f.gate_ready(bad,B,f.REPOSITORY))
  self.assertFalse(f.gate_ready(runs+[{**runs[0],'id':999,'conclusion':'failure'}],B,f.REPOSITORY))
  self.assertFalse(f.gate_ready(runs+[{**runs[0],'run_attempt':2,'status':'in_progress'}],B,f.REPOSITORY))

if __name__=='__main__':unittest.main()

class DeliveredOnce(unittest.TestCase):
 PATH='.github/workflows/android-play-deploy.yml'
 def answer(self,runs,jobs):
  from unittest.mock import patch
  with patch.object(f,'gh',return_value={'jobs':jobs}):return f.delivered(runs,A,f.REPOSITORY+'/'+self.PATH+'@refs/heads/main')
 def test_only_a_finished_delivery_of_the_same_commit_counts(self):
  run={'id':1,'path':self.PATH,'head_sha':A,'event':'workflow_run','conclusion':'success'}
  done=[{'name':'gate','conclusion':'success'},{'name':'deploy','conclusion':'success'}]
  self.assertTrue(self.answer([run],done))
  self.assertFalse(self.answer([run],[done[0],{'name':'deploy','conclusion':'skipped'}]))
  for change in ({'conclusion':'failure'},{'conclusion':None},{'head_sha':B},{'path':'.github/workflows/android-release.yml'},{'event':'workflow_dispatch'}):
   self.assertFalse(self.answer([{**run,**change}],done),change)
  self.assertFalse(self.answer([],done))

class GateCommand(unittest.TestCase):
 """The whole gate command, against the runs GitHub lists for one commit."""
 def gate(self,event_name,earlier=()):
  import contextlib,io,json,os
  from unittest.mock import patch
  repo={'full_name':f.REPOSITORY}
  checks=[{'id':i,'run_attempt':1,'path':p,'event':'push','head_branch':'main','head_sha':B,'head_repository':repo,'status':'completed','conclusion':'success'} for i,p in enumerate(sorted(f.WORKFLOWS))]
  deploys=[{'id':100+i,'path':DeliveredOnce.PATH,'head_sha':B,'event':event,'conclusion':outcome} for i,(event,outcome,_) in enumerate(earlier)]
  def gh(path):
   if path.endswith('/git/ref/heads/main'):return {'object':{'sha':B}}
   if '/jobs' in path:
    job=earlier[int(path.split('/runs/')[1].split('/')[0])-100][2]
    return {'jobs':[{'name':'gate','conclusion':'success'},{'name':'deploy','conclusion':job}]}
   return {'workflow_runs':checks+deploys}
  event={'repository':repo,'inputs':{'sha':B,'track':'internal'}} if event_name=='workflow_dispatch' else {'repository':repo,'workflow_run':{'head_sha':B,'head_branch':'main','event':'push','head_repository':repo,'name':'CI','conclusion':'success'}}
  with tempfile.TemporaryDirectory() as d:
   source=Path(d,'event.json');source.write_text(json.dumps(event));output=Path(d,'output')
   env={'GITHUB_EVENT_PATH':str(source),'GITHUB_EVENT_NAME':event_name,'GITHUB_REPOSITORY':f.REPOSITORY,'GITHUB_REF':'refs/heads/main','GITHUB_OUTPUT':str(output),'GITHUB_WORKFLOW_REF':f.REPOSITORY+'/'+DeliveredOnce.PATH+'@refs/heads/main'}
   log=io.StringIO()
   with patch.dict(os.environ,env),patch.object(f,'gh',side_effect=gh),patch('sys.argv',['release_flow.py','gate']),contextlib.redirect_stdout(log):f.main()
   return dict(line.split('=') for line in output.read_text().splitlines()),log.getvalue()
 def test_first_run_delivers(self):
  self.assertEqual(self.gate('workflow_run')[0],{'sha':B,'ready':'true'})
 def test_duplicate_run_is_a_named_no_op(self):
  output,log=self.gate('workflow_run',[('workflow_run','success','success')])
  self.assertEqual(output,{'sha':B,'ready':'false'})
  self.assertIn('::notice::This commit was already delivered',log)
 def test_failed_or_waiting_first_run_does_not_block_the_next(self):
  for earlier in [('workflow_run','failure','failure'),('workflow_run','cancelled','cancelled'),('workflow_run',None,None),('workflow_run','success','skipped')]:
   self.assertEqual(self.gate('workflow_run',[earlier])[0]['ready'],'true',earlier)
 def test_manual_run_still_delivers_after_an_automatic_one(self):
  self.assertEqual(self.gate('workflow_dispatch',[('workflow_run','success','success')])[0]['ready'],'true')
 def test_manual_run_to_another_track_does_not_skip_production(self):
  self.assertEqual(self.gate('workflow_run',[('workflow_dispatch','success','success')])[0]['ready'],'true')

class FinalGateRecheck(unittest.TestCase):
 def test_stale_or_newly_failed_checks_refuse_signing_and_publication(self):
  from unittest.mock import patch
  for current,ready in [(A,True),(B,False)]:
   with patch.object(f,'gh',return_value={'object':{'sha':current}}),patch.object(f,'workflow_runs',return_value=[]),patch.object(f,'gate_ready',return_value=ready):
    with self.assertRaises(ValueError):f.assert_ready(B)
  with patch.object(f,'gh',return_value={'object':{'sha':B}}),patch.object(f,'workflow_runs',return_value=[]),patch.object(f,'gate_ready',return_value=True):f.assert_ready(B)
 def test_workflow_pagination_is_complete(self):
  from unittest.mock import patch
  pages=[{'workflow_runs':[{'id':i} for i in range(100)]},{'workflow_runs':[{'id':100}]}]
  with patch.object(f,'gh',side_effect=pages) as call:
   self.assertEqual(len(f.workflow_runs(B)),101);self.assertEqual(call.call_count,2)

 def test_play_channel_config_maps_com_abastevo_with_monotonic_codes(self):
  import json
  play_cfg=json.loads(Path('release/android/play-channel.json').read_text())
  staging_cfg=json.loads(Path('release/android/channel.json').read_text())
  self.assertEqual(play_cfg['application_id'],'com.abastevo')
  self.assertEqual(play_cfg['channel'],'play-production')
  self.assertEqual(play_cfg['epoch'],staging_cfg['epoch'])
  self.assertGreaterEqual(play_cfg['base_code'],staging_cfg['base_code'])
  self.assertEqual(f.version_for(play_cfg,[play_cfg['epoch'],B]),{'name':'3.1.1','code':5})
