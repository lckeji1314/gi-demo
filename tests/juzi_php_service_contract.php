<?php
// Run with PHP 7.4+ and openssl. Fixtures replace all I/O and wallet effects.
$package=$argv[1]??'C:/Users/LeChuangbb/Desktop/29对接/套娃/juzi_sport_multi_taowa_20261025_php_go';
$fixture=sys_get_temp_dir().'/juzi-service-contract-'.bin2hex(random_bytes(8));
mkdir($fixture.'/lib',0700,true);
register_shutdown_function(function()use($fixture){foreach(['service.php','catalog.php','drills.php','runtime.php','bridge.php','lib/wallet_operation.php'] as $name)if(is_file($fixture.'/'.$name))unlink($fixture.'/'.$name);rmdir($fixture.'/lib');rmdir($fixture);});
foreach(['service.php','catalog.php','drills.php'] as $name)if(!copy($package.'/juzi_sport/'.$name,$fixture.'/'.$name))throw new RuntimeException('Fixture copy failed');
file_put_contents($fixture.'/runtime.php', <<<'PHP'
<?php
function juzi_secret(){return str_repeat('a',64);}
function juzi_prepare_tx($db,$source,$fn){return $fn();}
function juzi_response_message($data,$fallback=''){return $data['msg']??$fallback;}
function juzi_settings(){return ['key'=>''];}
PHP
);
file_put_contents($fixture.'/bridge.php', <<<'PHP'
<?php
function juzi_remote($source,$act,$payload=[]){$GLOBALS['actions'][]=$act;return $source['_transport']($act,$payload);}
function juzi_bridge_call($source,$act,$payload=[]){return juzi_remote($source,$act,$payload);}
function juzi_cost($source,$config){return '1.0000';}
function juzi_sync_refund($db,$source,$order,$progress){$GLOBALS['refund_source']=$source;return $order;}
function juzi_source_order($source,$order){return $source['progress'];}
function juzi_explicit_rejection($reply,$kind){return !empty($reply['known'])&&($reply['data']['code']??null)===-1&&in_array($reply['data']['operationState']??null,['rejected','not_submitted'],true);}
PHP
);
file_put_contents($fixture.'/lib/wallet_operation.php', <<<'PHP'
<?php
function juzi_wallet_rate_decimal($v,$money=false){if(!is_numeric($v))throw new RuntimeException('Invalid money');return bcadd((string)$v,'0',4);}
function juzi_wallet_ledger_amount($v){return juzi_wallet_rate_decimal($v,true);}
function juzi_wallet_ledger_user($db,$uid,$rate=null){return ['money'=>'100.0000','addprice'=>'1.0000'];}
function juzi_wallet_operation_reserve_locked($db,$business,$uid,$amount,$rate,$fingerprint,$label){$GLOBALS['reserves']++;return ['ref'=>'request:test','id'=>11,'uid'=>$uid,'amount'=>$amount];}
function juzi_wallet_ledger_exec($db,$sql,$types,$params){return $db->stmt_exec($sql,$types,$params);}
function juzi_wallet_ledger_read_rows($db,$sql,$types,$params){$GLOBALS['last_search']=[$sql,$types,$params];return [];}
function juzi_wallet_operation_tx($db,$fn){return $fn();}
function juzi_wallet_operation_parent($db,$receipt){return [['id'=>11,'refunded_basis'=>'0.0000'],['operation'=>['state'=>'pending']]];}
PHP
);
require $fixture.'/service.php';
function check($condition,$message){if(!$condition)throw new RuntimeException($message);}
function rejects($fn,$message){try{$fn();}catch(Throwable $e){return;}throw new RuntimeException($message);}
class ContractDB {
    public $juziService='ttts',$operations=[],$orders=[],$writes=[],$reads=[],$pending=null;
    public function get_stmt_row($sql,$types='',$params=[]){
        $this->reads[]=[$sql,$types,$params];
        if(strpos($sql,'FROM xl_study_juzi_sport_op')!==false){
            if(strpos($sql,'WHERE id=?')!==false){$row=$this->operations[$params[0]]??null;return $row&&$row['uid']===$params[1]&&$row['service']===end($params)?$row:null;}
            return $this->pending;
        }
        if(strpos($sql,'FROM xl_study_juzi_sport WHERE id=?')!==false){$row=$this->orders[$params[0]]??null;return $row&&$row['service']===end($params)?$row:null;}
        throw new RuntimeException('Unexpected read: '.$sql);
    }
    public function get_row($sql){return ['id'=>7];}
    public function stmt_exec($sql,$types,$params){
        check(strlen($types)===count($params),'SQL bind arity changed: '.$sql);$this->writes[]=[$sql,$types,$params];
        if(strpos($sql,'INSERT INTO xl_study_juzi_sport_op(')===0){$this->operations[$params[0]]=['id'=>$params[0],'uid'=>$params[1],'kind'=>$params[2],'order_id'=>$params[3],'state'=>'prepared','fingerprint'=>$params[4],'payload_cipher'=>$params[5],'receipt_json'=>$params[6],'school'=>$params[7],'account'=>$params[8],'service'=>$params[9]];}
        elseif(strpos($sql,'INSERT INTO xl_study_juzi_sport(')===0){$this->orders[7]=['id'=>7,'uid'=>$params[0],'yid'=>$params[1],'school'=>$params[2],'account'=>$params[3],'work_mode'=>$params[4],'base_unit'=>$params[5],'quantity'=>$params[6],'detail_json'=>$params[7],'service'=>$params[8],'finished'=>0,'status'=>'正常','today_status'=>'未登录','created_at'=>'test','updated_at'=>'test'];}
        elseif(strpos($sql,"UPDATE xl_study_juzi_sport_op SET state='success'")===0){$op=&$this->operations[$params[3]];$op['order_id']=$params[0];$op['ack_json']=$params[1];$op['school']=$params[2];$op['state']='success';$op['payload_cipher']='';}
        elseif(strpos($sql,'UPDATE xl_study_juzi_sport SET school=')===0){check(strpos($sql,'AND service=?')!==false,'school update lost service scope');$this->orders[$params[1]]['school']=$params[0];}
        elseif(strpos($sql,'UPDATE xl_study_juzi_sport SET finished=')===0){$o=&$this->orders[$params[4]];$o['finished']=$params[0];$o['status']=$params[1];$o['today_status']=$params[2];$o['detail_json']=$params[3];}
        elseif(strpos($sql,'UPDATE xl_study_juzi_wallet_ledger SET order_ref=')!==0)throw new RuntimeException('Unexpected write: '.$sql);
        return 1;
    }
}
$form=['service'=>'ttts','school'=>'','user'=>'student','pass'=>'test-password','sportNum'=>10,'startDate'=>date('Y-m-d'),'distance'=>0,'workMode'=>'homework','norunWeekDay'=>[],'speedRange'=>[5,8],'startTimeRange'=>'08:00~10:00'];
check(juzi_form($form)['school']==='','automatic school rejected');$without=$form;unset($without['school']);check(juzi_form($without)['school']==='','omitted school rejected');
foreach(['tsn','tsn2','yyd','hqt'] as $service){$multi=$form;$multi['service']=$service;rejects(function()use($multi){juzi_form($multi);},'empty school accepted outside daily jump');}
check(juzi_drill_plan('[{"key":"jump"}]')===[['key'=>'jump','grade'=>'S']],'JSON plan/default grade failed');
foreach([null,'null','{}',[['key'=>'jump'],['key'=>'jump']],[['key'=>'jump','grade'=>'a']]] as $bad)rejects(function()use($bad){juzi_drill_plan($bad);},'invalid plan accepted');
$GLOBALS['actions']=[];$GLOBALS['reserves']=0;$dictionaryName='跳绳作业';
$source=['service'=>'ttts','_transport'=>function($act,$payload)use(&$dictionaryName){
    check($act==='drill','unexpected external action: '.$act);return ['known'=>true,'data'=>['code'=>1,'data'=>[
        ['enabled'=>true,'drillKey'=>'jump','name'=>$dictionaryName,'gradeOptions'=>['S','A'],'freePractice'=>false],
        ['enabled'=>1,'drillKey'=>'legacy','name'=>'旧接口项目','gradeOptions'=>'S, A'],
        ['enabled'=>false,'drillKey'=>'disabled']]]];
}];
$list=juzi_drills($source)['data'];check(count($list)===2&&$list[0]['freePractice']===false&&$list[1]['freePractice']===null,'dynamic classification changed');
$planForm=$form;$planForm['drillPlan']=[['key'=>'jump','grade'=>'A','name'=>'不可信名称']];
$prepared=juzi_prepare_form($source,$planForm);check($prepared['drillPlan'][0]['name']==='跳绳作业','authoritative dictionary snapshot missing');
$run=$planForm;$run['workMode']='run';$run['distance']=1;check(!isset(juzi_form($run)['drillPlan']),'run-only kept homework');
$badPlan=$planForm;$badPlan['drillPlan']=[['key'=>'disabled','grade'=>'S']];rejects(function()use($source,$badPlan){juzi_prepare_form($source,$badPlan);},'disabled selection accepted');
check(juzi_school_matches('','识别大学','ttts')&&!juzi_school_matches('原校','异校','ttts')&&!juzi_school_matches('','识别大学','hqt'),'school identity validation changed');
check(juzi_account_key('ttts','','student')===juzi_account_key('ttts','识别大学','student'),'school discovery bypasses account lock');
$db=new ContractDB();$planForm['requestId']=str_repeat('b',32);$planForm['quotedAmount']='10.0000';
$op=juzi_begin($db,['uid'=>2,'addprice'=>'1.0000'],[],$source,'order',$planForm);$context=juzi_open($op['payload_cipher']);
check($context['request']['drillPlan']===[['key'=>'jump','grade'=>'A']]&&!isset($context['request']['orders'][0]['drillPlan']),'recovery request plan placement changed');
check($context['drill_snapshot'][0]['name']==='跳绳作业','saved name snapshot missing');
$dictionaryName='改名后的作业';$calls=count($GLOBALS['actions']);
$retry=$planForm;$retry['drillPlan']='[{"key":"jump","grade":"A"}]';$recovered=juzi_begin($db,['uid'=>2,'addprice'=>'1.0000'],[],$source,'order',$retry);
check($recovered['id']===$op['id']&&count($GLOBALS['actions'])===$calls&&$GLOBALS['reserves']===1,'retry reloaded dictionary or reserved again');
$changed=$retry;$changed['drillPlan']=[['key'=>'jump','grade'=>'S']];rejects(function()use($db,$source,$changed){juzi_begin($db,['uid'=>2,'addprice'=>'1.0000'],[],$source,'order',$changed);},'changed plan reused original request');
$ack=['yid'=>'p_31','school'=>'识别大学','quantity'=>10,'base_unit'=>'1.0000'];$db->operations[$op['id']]['ack_json']=json_encode($ack);$db->operations[$op['id']]['state']='acknowledged';
$result=juzi_finish($db,$db->operations[$op['id']],$source);check($result['receipt']['school']==='识别大学','identified school missing from receipt');
$saved=json_decode($db->orders[7]['detail_json'],true);check($saved['drillPlan'][0]['name']==='跳绳作业','settlement reloaded name after dictionary rename');
$writes=count($db->writes);juzi_run($db,$source,$db->operations[$op['id']]);check(count($db->writes)===$writes&&$GLOBALS['reserves']===1,'settled request repeated wallet mutation');
$order=$db->orders[7];$order['school']='';$db->orders[7]=$order;$progress=juzi_detail(['school'=>'后续识别大学','sportNum'=>10,'finishNum'=>2,'status'=>'正常','todayStatus'=>'待执行','orderData'=>[]],$order);
juzi_save_progress($db,$order,$progress,$source);check($db->orders[7]['school']==='后续识别大学'&&$progress['detail']['drillPlan'][0]['name']==='跳绳作业','sync lost school or snapshot');
$progress['status']='已退款';juzi_save_progress($db,$db->orders[7],$progress,['service'=>'ttts','marker'=>'refund-source']);check($GLOBALS['refund_source']['marker']==='refund-source','refund sync lost source');
$db->pending=['uid'=>3,'kind'=>'order','state'=>'unknown'];rejects(function()use($db){juzi_pending_account($db,'识别大学','student');},'pending account bypassed');
$last=end($db->reads);check(strpos($last[0],"(school=? OR school='' OR ?='')")!==false&&end($last[2])==='ttts','pending lookup lost wildcard or service scope');
$GLOBALS['juzi_api_external']=true;juzi_page_rows($db,1,2,false,false,'50%_test');list($sql,$types,$params)=$GLOBALS['last_search'];
check(strpos($sql,'uid=?')!==false&&strpos($sql,'service=?')!==false&&strpos($sql,'50%_test')===false&&$params[0]===1&&$params[1]==='ttts'&&$params[2]==='%50!%!_test%'&&end($params)===20,'search escaped params or external UID1 scope changed');
juzi_page_rows($db,1,1,false,true,'中文校名');list($sql,$types,$params)=$GLOBALS['last_search'];check(strpos($sql,'COUNT(*) AS total')!==false&&strpos($sql,'OFFSET')===false&&strpos($sql,'yid LIKE')===false,'search count or Unicode handling changed');
echo "PASS: PHP school, dynamic drills, snapshots, replay, wallet idempotency, search scope and refund-source contracts\n";
