<?php
// Offline checks against copied package sources and an in-memory SQLite wallet.
if(PHP_SAPI!=='cli'){http_response_code(404);exit;}
$package=isset($argv[1])?rtrim($argv[1],'/\\'):'';
if(!is_file($package.'/juzi_sport/bridge.php')){fwrite(STDERR,"Usage: php tests/juzi_php_refund_contract.php <PHP package>\n");exit(2);}
set_error_handler(function($severity,$message,$file,$line){throw new ErrorException($message,0,$severity,$file,$line);});
$fixture=sys_get_temp_dir().'/juzi-refund-contract-'.bin2hex(random_bytes(6));
mkdir($fixture.'/lib',0777,true);
$fixture=realpath($fixture);
$fixtureFiles=['service.php','bridge.php','runtime.php','dock.php','catalog.php','drills.php','database.php','lib/wallet_operation.php','lib/wallet_ledger.php','lib/wallet_rate.php'];
register_shutdown_function(function()use($fixture,$fixtureFiles){
    // Remove only this run's exact, resolved fixture and known files.
    if(dirname($fixture)!==realpath(sys_get_temp_dir())||!preg_match('/^juzi-refund-contract-[a-f0-9]{12}$/D',basename($fixture)))return;
    foreach(array_merge($fixtureFiles,['default.config.php']) as $file){$path=$fixture.'/'.$file;if(is_file($path))unlink($path);}
    if(is_dir($fixture.'/lib'))rmdir($fixture.'/lib');
    if(is_dir($fixture))rmdir($fixture);
});
foreach($fixtureFiles as $file){
    if(!copy($package.'/juzi_sport/'.$file,$fixture.'/'.$file))throw new RuntimeException('Unable to copy public test sources');
}
// Never read or copy either real configuration file from the supplied package.
file_put_contents($fixture.'/default.config.php',"<?php return ".var_export(['url'=>'https://example.com','secret'=>str_repeat('a',64),'uid'=>'fixture','key'=>'fixture-placeholder','enabled'=>true,'prices'=>array_fill_keys(['ttts','tsn','tsn2','yyd','hqt'],'1')],true).";");
require $fixture.'/service.php';require $fixture.'/database.php';
function jr_same($expected,$actual,$label=''){if($expected!==$actual)throw new RuntimeException($label.': '.var_export($actual,true));}
function jr_throws(callable $fn){try{$fn();}catch(Throwable $e){return;}throw new RuntimeException('Expected failure');}
class JuziRefundFixtureDB {
    public $pdo;public $juziService;public $failLog=false;
    public function __construct($service='ttts'){
        $this->juziService=$service;$this->pdo=new PDO('sqlite::memory:');$this->pdo->setAttribute(PDO::ATTR_ERRMODE,PDO::ERRMODE_EXCEPTION);
        foreach([
            'CREATE TABLE qingka_wangke_user(uid INTEGER PRIMARY KEY,money TEXT,addprice TEXT)',
            'CREATE TABLE qingka_wangke_log(uid INTEGER,type TEXT,text TEXT,money TEXT,smoney TEXT,ip TEXT,addtime TEXT)',
            "CREATE TABLE xl_study_juzi_sport(id INTEGER PRIMARY KEY,uid INTEGER,yid TEXT,school TEXT,account TEXT,service TEXT,quantity INTEGER,finished INTEGER,status TEXT,today_status TEXT,detail_json TEXT,updated_at TEXT)",
            "CREATE TABLE xl_study_juzi_sport_op(id TEXT PRIMARY KEY,uid INTEGER,order_id INTEGER,kind TEXT,state TEXT,fingerprint TEXT,payload_cipher TEXT,receipt_json TEXT,ack_json TEXT,school TEXT,account TEXT,service TEXT,created_at TEXT DEFAULT CURRENT_TIMESTAMP,updated_at TEXT)",
            "CREATE TABLE xl_study_juzi_wallet_ledger(id INTEGER PRIMARY KEY AUTOINCREMENT,event_key TEXT UNIQUE,uid INTEGER,business TEXT,order_ref TEXT,entry_type TEXT,parent_id INTEGER,wallet_amount TEXT,wallet_rate TEXT,basis_amount TEXT,refunded_basis TEXT DEFAULT '0.0000',metadata_json TEXT)"
        ] as $sql)$this->pdo->exec($sql);
        $this->pdo->exec("INSERT INTO qingka_wangke_user VALUES(2,'10.0000','4.0000')");
        $this->stmt_exec('INSERT INTO xl_study_juzi_sport VALUES(7,2,?,?,?,?,10,2,?,?,?,NULL)','sssssss',['p_31','测试大学','student',$service,'正常','待跑步','{}']);
        $meta=json_encode(['version'=>1,'refundable'=>'10.0000','initial'=>true,'juzi_times'=>10,'operation'=>['state'=>'confirmed']]);
        $this->stmt_exec("INSERT INTO xl_study_juzi_wallet_ledger(event_key,uid,business,order_ref,entry_type,wallet_amount,wallet_rate,basis_amount,refunded_basis,metadata_json) VALUES('charge',2,'juzi_sport',?,'charge','-10.0000','2.0000','10.0000','0.0000',?)",'ss',[juzi_order_ref($this->order()),$meta]);
    }
    private function sql($sql){return str_replace(['START TRANSACTION',' FOR UPDATE','NOW()'],['BEGIN TRANSACTION','','CURRENT_TIMESTAMP'],$sql);}
    public function query($sql){return $this->pdo->exec($this->sql($sql))!==false;}
    public function stmt_query($sql,$types='',$params=[]){
        if(strlen($types)!==count($params))throw new RuntimeException('SQL bind count mismatch');
        if($this->failLog&&strpos($sql,'INSERT INTO qingka_wangke_log')!==false)throw new RuntimeException('Injected ledger failure');
        $stmt=$this->pdo->prepare($this->sql($sql));$stmt->execute($params);return $stmt;
    }
    public function stmt_fetch($stmt){return $stmt->fetch(PDO::FETCH_ASSOC);}
    public function get_stmt_row($sql,$types='',$params=[]){return $this->stmt_query($sql,$types,$params)->fetch(PDO::FETCH_ASSOC)?:null;}
    public function stmt_exec($sql,$types='',$params=[]){return $this->stmt_query($sql,$types,$params)->rowCount();}
    public function get_row($sql){if(strpos($sql,'LAST_INSERT_ID')!==false)return ['id'=>$this->pdo->lastInsertId()];return $this->pdo->query($this->sql($sql))->fetch(PDO::FETCH_ASSOC);}
    public function order(){return juzi_order($this,7,2);}
    public function balance(){return bcadd($this->pdo->query('SELECT money FROM qingka_wangke_user WHERE uid=2')->fetchColumn(),'0',4);}
    public function operation($state='unknown'){
        $rid=str_repeat('b',32);$context=['request'=>['service'=>$this->juziService,'requestId'=>$rid,'yids'=>['p_31']],'before_quantity'=>10,'quantity'=>0];
        $ack=['yid'=>'p_31','refund_times'=>7,'verified_finished'=>3];
        $this->stmt_exec("INSERT INTO xl_study_juzi_sport_op(id,uid,order_id,kind,state,fingerprint,payload_cipher,receipt_json,ack_json,school,account,service) VALUES(?,2,7,'refund',?,'fixture',?,'[]',?,'测试大学','student',?)",'sssss',[$rid,$state,juzi_seal($context),json_encode($ack),$this->juziService]);
        return juzi_operation($this,$rid,2);
    }
}
function jr_wire($service='ttts'){
    return ['code'=>1,'id'=>31,'requestId'=>str_repeat('c',32),'operationState'=>'success','operationKind'=>'refund','receipt'=>['orderId'=>31,'service'=>$service,'school'=>'测试大学','account'=>'student','totalQuantity'=>10,'finished'=>3,'refundedTimes'=>7,'refundedAmount'=>'7.123456']];
}
function jr_source($service,array &$calls,$wire=null){
    if($wire===null)$wire=jr_wire($service);
    return ['service'=>$service,'_transport'=>function($act,$payload)use(&$calls,$wire){$calls[]=$act;if($act!=='refund_receipt')throw new RuntimeException('Unexpected upstream mutation');return ['known'=>true,'not_sent'=>false,'data'=>$wire];}];
}
$tests=[];
$tests['six decimal supplier receipt is preserved']=function(){jr_same('7.123456',juzi_upstream_refund_amount('7.123456'));foreach(['-1','1e2','1.1234567',null,[]] as $bad)jr_throws(function()use($bad){juzi_upstream_refund_amount($bad);});};
$tests['unknown refund never resubmits or recovers']=function(){
    foreach(['not_found','prepared','unknown','acknowledged'] as $state){$calls=[];$rid=str_repeat('b',32);$s=['service'=>'ttts','_transport'=>function($act,$payload)use(&$calls,$state,$rid){$calls[]=$act;return ['known'=>true,'data'=>['code'=>1,'requestId'=>$rid,'operationKind'=>'refund','operationState'=>$state]];}];
        $r=juzi_remote($s,'refund',['requestId'=>$rid,'yids'=>['p_31'],'_may_have_sent'=>true]);jr_same(['operation'],$calls);jr_same('unknown',$r['data']['operationState']);
    }
};
$tests['drill plan stays alongside single order fields']=function(){
    $calls=[];$rid=str_repeat('b',32);$plan=[['key'=>'rope','grade'=>'A']];
    $s=['service'=>'ttts','_transport'=>function($act,$payload)use(&$calls,$rid,$plan){$calls[]=$act;if($act==='operation')return ['known'=>true,'data'=>['code'=>1,'requestId'=>$rid,'operationState'=>'not_found']];jr_same($plan,$payload['drillPlan']);jr_same('student',$payload['user']);jr_same(false,isset($payload['orders']));return ['known'=>true,'data'=>$act==='quote'?['code'=>1,'amount'=>'1.0000']:['code'=>1]];}];
    juzi_remote($s,'order',['service'=>'ttts','requestId'=>$rid,'orders'=>[['school'=>'','user'=>'student']],'drillPlan'=>$plan]);jr_same(['operation','quote','order'],$calls);
};
$tests['platform refund credits local paid basis exactly once']=function(){
    foreach(['ttts','tsn2'] as $service){$db=new JuziRefundFixtureDB($service);$calls=[];$s=jr_source($service,$calls);$o=juzi_sync_refund($db,$s,$db->order(),['finished'=>3]);jr_same('已退款',$o['status']);jr_same('24.0000',$db->balance());jr_same(3,(int)$o['finished']);
        $result=juzi_settled_refund_result($db,$o);jr_same(7,$result['receipt']['orderId']);jr_same(10,$result['receipt']['totalQuantity']);jr_same('14.0000',$result['receipt']['refundedAmount']);jr_same(false,isset($result['receipt']['yid']));
        $op=juzi_refund_success_operation($db,$o);jr_same('7.123456',json_decode($op['ack_json'],true)['upstream_refunded_amount']);juzi_sync_refund($db,$s,$o,['finished'=>3]);jr_same('24.0000',$db->balance());jr_same(['refund_receipt'],$calls);
    }
};
$tests['unknown original refund is completed in place']=function(){
    $db=new JuziRefundFixtureDB();$original=$db->operation();$calls=[];$s=jr_source('ttts',$calls);$o=juzi_sync_refund($db,$s,$db->order(),['finished'=>3]);$r=juzi_settled_refund_result($db,$o);jr_same($original['id'],$r['requestId']);jr_same(1,(int)$db->pdo->query('SELECT COUNT(*) FROM xl_study_juzi_sport_op')->fetchColumn());
};
$tests['acknowledged refund settles without supplier']=function(){
    $db=new JuziRefundFixtureDB();$db->operation('acknowledged');$s=['service'=>'ttts','_transport'=>function(){throw new RuntimeException('Supplier must not be contacted');}];juzi_sync_refund($db,$s,$db->order(),['finished'=>3]);jr_same('24.0000',$db->balance());
};
$tests['failed ledger transaction rolls back then recovers offline']=function(){
    $db=new JuziRefundFixtureDB();$db->failLog=true;$calls=[];$s=jr_source('ttts',$calls);jr_throws(function()use($db,$s){juzi_sync_refund($db,$s,$db->order(),['finished'=>3]);});jr_same('10.0000',$db->balance());jr_same('acknowledged',$db->pdo->query('SELECT state FROM xl_study_juzi_sport_op')->fetchColumn());
    $db->failLog=false;$s['_transport']=function(){throw new RuntimeException('Recovery must use stored receipt');};juzi_sync_refund($db,$s,$db->order(),['finished'=>3]);jr_same('24.0000',$db->balance());
};
$tests['mismatched receipt never credits']=function(){
    foreach(['school','account','totalQuantity','finished','refundedTimes','service','refundedAmount'] as $field){$db=new JuziRefundFixtureDB();$wire=jr_wire();$wire['receipt'][$field]=in_array($field,['totalQuantity','finished','refundedTimes'],true)?99:'invalid';$calls=[];$s=jr_source('ttts',$calls,$wire);jr_throws(function()use($db,$s){juzi_sync_refund($db,$s,$db->order(),['finished'=>3]);});jr_same('10.0000',$db->balance());jr_same(0,(int)$db->pdo->query('SELECT COUNT(*) FROM xl_study_juzi_sport_op')->fetchColumn());}
};
$tests['settlement receipt respects service and owner']=function(){
    $db=new JuziRefundFixtureDB();$calls=[];juzi_sync_refund($db,jr_source('ttts',$calls),$db->order(),['finished'=>3]);$o=$db->order();$o['uid']=3;jr_throws(function()use($db,$o){juzi_settled_refund_result($db,$o);});$o=$db->order();$o['service']='hqt';jr_throws(function()use($db,$o){juzi_settled_refund_result($db,$o);});
};
$tests['unknown original lookup falls back to settled receipt without mutation']=function(){
    $db=new JuziRefundFixtureDB();$op=$db->operation();$calls=[];$s=['service'=>'ttts','_transport'=>function($act,$payload)use(&$calls,$op){$calls[]=$act;if($act==='operation')return ['known'=>true,'data'=>['code'=>1,'requestId'=>$op['id'],'operationState'=>'not_found']];if($act==='sync')return ['known'=>true,'data'=>['code'=>1,'data'=>['id'=>31,'service'=>'ttts','school'=>'测试大学','account'=>'student','quantity'=>10,'finished'=>3,'status'=>'已退款','todayStatus'=>'已退款','detail'=>[]]]];if($act==='refund_receipt')return ['known'=>true,'data'=>jr_wire()];throw new RuntimeException('Unexpected mutation');}];
    juzi_confirm_refund_receipt($db,$s,$op);jr_same(['operation','sync','refund_receipt'],$calls);jr_same('24.0000',$db->balance());
};
$failures=0;foreach($tests as $name=>$test){try{$test();echo "PASS ".$name."\n";}catch(Throwable $e){$failures++;fwrite(STDERR,"FAIL ".$name.": ".$e->getMessage()." at ".$e->getFile().":".$e->getLine()."\n");}}
echo count($tests)." offline contract groups; ".$failures." failures\n";
exit($failures?1:0);
