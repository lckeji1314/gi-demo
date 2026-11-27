<?php
// Cross-language contract runner. Only the in-memory transport below is used.
$package = getenv('JUZI_PHP_PACKAGE');
if (!$package || !is_file($package.'/juzi_sport/service.php')) throw new RuntimeException('Set JUZI_PHP_PACKAGE');
require $package.'/juzi_sport/service.php';
$fixture = json_decode(stream_get_contents(STDIN), true, 24, JSON_THROW_ON_ERROR);
$mode = $fixture['mode'];
if ($mode === 'drill') {
    $source = ['service'=>'ttts','_transport'=>function($act,$payload)use($fixture){
        if ($act!=='drill'||$payload['service']!=='ttts'||$payload['enabledOnly']!==1) throw new RuntimeException('Unexpected dictionary request');
        return juzi_bridge_decode($fixture['wire']);
    }];
    echo json_encode(juzi_response(juzi_drills($source)),JSON_THROW_ON_ERROR|JSON_UNESCAPED_UNICODE);
} elseif ($mode === 'refund') {
    $reply = juzi_bridge_decode($fixture['wire']);
    if (!$reply['known']) throw new RuntimeException('Unrecognized Go receipt');
    $d = $reply['data'];
    $context=['request'=>['service'=>'ttts','requestId'=>$d['requestId'],'yids'=>['p_7']],'before_quantity'=>10,'quantity'=>0];
    $ack = juzi_accept(['kind'=>'refund'],$context,$d);
    if ($ack['yid']!=='p_7'||$ack['refund_times']!==8||$d['receipt']['refundedAmount']!=='4.123456') throw new RuntimeException('Refund identity or precision changed');
    // Another PHP hop uses the same public envelope. Its own wallet amount is
    // supplied by that hop's settlement, never by copying the supplier amount.
    echo json_encode(juzi_response($d),JSON_THROW_ON_ERROR|JSON_UNESCAPED_UNICODE);
} elseif ($mode === 'order') {
    $calls=[];$plan=[['key'=>'rope','grade'=>'A']];$rid=str_repeat('a',32);
    $source=['service'=>'ttts','_transport'=>function($act,$payload)use(&$calls,$rid){
        $calls[]=['act'=>$act,'payload'=>$payload];
        if ($act==='operation') $data=['requestId'=>$rid,'operationState'=>'not_found'];
        elseif ($act==='quote') $data=['amount'=>'1.2345'];
        elseif ($act==='order') $data=['id'=>7,'requestId'=>$rid,'operationState'=>'success','operationKind'=>'order','receipt'=>['orderId'=>7,'service'=>'ttts','school'=>'识别学校','account'=>'runner','quantity'=>10]];
        else throw new RuntimeException('Unexpected mutation');
        return juzi_bridge_decode(json_encode(['success'=>true,'code'=>200,'message'=>'成功','data'=>$data],JSON_THROW_ON_ERROR));
    }];
    $form=['school'=>'','user'=>'runner','pass'=>'fixture-password','sportNum'=>10,'startDate'=>'2026-11-02','workMode'=>'homework','distance'=>0,'norunWeekDay'=>[],'speedRange'=>[3,8],'startTimeRange'=>'08:00~09:00'];
    $reply=juzi_remote($source,'order',['service'=>'ttts','requestId'=>$rid,'orders'=>[$form],'drillPlan'=>$plan]);
    if (!$reply['known']||$reply['data']['operationState']!=='success') throw new RuntimeException('Order failed');
    if (array_column($calls,'act')!==['operation','quote','order']) throw new RuntimeException('Unsafe mutation flow');
    foreach (array_slice($calls,1) as $call) if (($call['payload']['drillPlan']??null)!==$plan||isset($call['payload']['orders'])||$call['payload']['school']!=='') throw new RuntimeException('Plan must remain beside school and user');
    echo json_encode($calls[2]['payload'],JSON_THROW_ON_ERROR|JSON_UNESCAPED_UNICODE);
} elseif ($mode === 'protocol') {
    $urls=[];
    foreach (['https://example.com','https://example.com/','https://example.com/api/v1','https://example.com/api/v1/juzi_sport/api.php'] as $url) $urls[]=juzi_docking_endpoint($url);
    foreach (['http://127.0.0.1','https://example.com/api/../v1','https://example.com/?key=secret'] as $bad) {
        try { juzi_docking_endpoint($bad); throw new LogicException('Unsafe endpoint accepted'); }
        catch (JuziInputException $expected) {}
    }
    $error=juzi_bridge_decode('{"success":false,"code":409,"message":"项目等级已变化","data":{"operationState":"not_submitted"}}');
    $nested=juzi_response($error['data']);
    if ($nested['success']||$nested['message']!=='项目等级已变化'||$nested['data']['operationState']!=='not_submitted') throw new RuntimeException('Failure state lost');
    echo json_encode(['urls'=>$urls,'error'=>$nested],JSON_THROW_ON_ERROR|JSON_UNESCAPED_UNICODE);
} else throw new RuntimeException('Unknown fixture mode');
