<?php
// Offline contract checks: php tests/pojie_php_contract.php <unpacked PHP package>
if (PHP_SAPI !== 'cli') { http_response_code(404); exit; }
$package = isset($argv[1]) ? rtrim($argv[1], '/\\') : '';
if ($package === '' || !is_file($package . '/pojie/docking.php')) {
    fwrite(STDERR, "Usage: php tests/pojie_php_contract.php <unpacked PHP package>\n");
    exit(2);
}

set_error_handler(function ($severity, $message, $file, $line) {
    throw new ErrorException($message, 0, $severity, $file, $line);
});

// Configuration reads and ownership checks use memory only. No host bootstrap,
// database connection, DNS lookup or HTTP transport is invoked by this script.
$GLOBALS['pojie_contract_config'] = [];
function pojie_cfg_raw() { return $GLOBALS['pojie_contract_config']; }
function pojie_parent($action, $input = [])
{
    if (isset($GLOBALS['pojie_contract_transport'])) return $GLOBALS['pojie_contract_transport']($action, $input);
    if ($action !== 'detail' || !isset($GLOBALS['pojie_contract_parent'])) {
        throw new RuntimeException('unexpected parent request in offline test');
    }
    contract_same(['yid'=>'pj-parent-example'], $input);
    return $GLOBALS['pojie_contract_parent'];
}
require_once $package . '/pojie/config.php';
require_once $package . '/pojie/core.php';

function contract_same($expected, $actual, $label = '')
{
    if ($expected !== $actual) {
        throw new RuntimeException($label . ': expected ' . var_export($expected, true) . ', got ' . var_export($actual, true));
    }
}
function contract_true($condition, $label = '') { contract_same(true, (bool)$condition, $label); }
function contract_decode(array $response, $http = 200)
{
    return pojie_docking_decode(json_encode($response, JSON_UNESCAPED_UNICODE), $http);
}
function contract_roundtrip(array $response, $http = 200) { return pojie_response(contract_decode($response, $http)); }

$tests = [];
$validAddresses = [
    'https://example.com' => 'https://example.com/pojie/upstream.php',
    'https://example.com/' => 'https://example.com/pojie/upstream.php',
    'https://example.com/api/v1' => 'https://example.com/api/v1/pojie/upstream.php',
    'https://example.com/api/v1/' => 'https://example.com/api/v1/pojie/upstream.php',
    'https://example.com/tenant/site/' => 'https://example.com/tenant/site/pojie/upstream.php',
    'https://example.com/tenant/api/v1' => 'https://example.com/tenant/api/v1/pojie/upstream.php',
    'https://example.com/pojie/upstream.php' => 'https://example.com/pojie/upstream.php',
    'https://example.com/pojie/api.php/' => 'https://example.com/pojie/upstream.php',
    'https://example.com/tenant/api/v1/pojie/upstream.php/' => 'https://example.com/tenant/api/v1/pojie/upstream.php',
    'https://example.com/tenant/pojie' => 'https://example.com/tenant/pojie/upstream.php',
    'https://EXAMPLE.com:8443/api/v1' => 'https://example.com:8443/api/v1/pojie/upstream.php',
];
foreach ($validAddresses as $address => $expected) {
    $tests['URL ' . $address] = function () use ($address, $expected) {
        contract_same($expected, pojie_docking_endpoint($address));
        contract_same($expected, pojie_docking_endpoint(pojie_docking_endpoint($address)), 'endpoint remains stable');
    };
}
$invalidAddresses = [
    '', 'example.com', 'ftp://example.com', 'https://localhost',
    'https://service.internal', 'https://127.0.0.1', 'https://10.0.0.1',
    'https://[::1]', 'https://example.com:0', 'https://example.com:65536',
    'https://user:pass@example.com', 'https://example.com/?key=placeholder',
    'https://example.com/#fragment', 'https://example.com/a/../b',
    'https://example.com/a/./b', 'https://example.com/a//b',
    'https://example.com/%2e%2e/private', 'https://example.com/other.php',
    "https://example.com/line\nbreak", 'https://example.com\\private',
];
foreach ($invalidAddresses as $index => $address) {
    $tests['invalid URL ' . $index] = function () use ($address) {
        contract_same('', pojie_docking_base($address));
        try { pojie_docking_endpoint($address); }
        catch (PojieInputException $e) { return; }
        throw new RuntimeException('invalid endpoint was accepted');
    };
}
$tests['configuration starts empty and keeps the configured prefix'] = function () {
    $GLOBALS['pojie_contract_config'] = [];
    contract_same('', pojie_default_url());
    $values = pojie_dock_form_values();
    foreach (['url', 'admin', 'token'] as $field) contract_same('', $values[$field]);
    contract_same(false, pojie_credentials_ready());
    $GLOBALS['pojie_contract_config'] = ['url'=>'https://example.com/api/v1/', 'admin'=>'UExample', 'token'=>'example-key'];
    contract_same('https://example.com/api/v1', pojie_dock_form_values()['url']);
    contract_same(true, pojie_credentials_ready());
    $GLOBALS['pojie_contract_config'] = [];
};
$tests['standard success preserves data and business extras'] = function () {
    $data = ['yid'=>'pj-example', 'run_times'=>3, 'records'=>[['distance'=>'1.50']]];
    $output = contract_roundtrip(['success'=>true, 'code'=>200, 'message'=>'已受理订单', 'msg'=>'旧提示',
        'data'=>$data, 'yid'=>'pj-example', 'money'=>'12.3400', 'total'=>9, 'pagination'=>['page'=>1]]);
    contract_same(true, $output['success']);
    contract_same(200, $output['code']);
    contract_same('已受理订单', $output['message']);
    contract_same($data, $output['data']);
    contract_same('pj-example', $output['yid']);
    contract_same('12.3400', $output['money']);
    contract_same(9, $output['total']);
    contract_same(['page'=>1], $output['pagination']);
    foreach (['msg', 'http', '_business_code', '_uncertain'] as $field) contract_same(false, array_key_exists($field, $output), $field);
};
$tests['standard rejection preserves actionable upstream message'] = function () {
    $output = contract_roundtrip(['success'=>false, 'code'=>422, 'message'=>'所选学校尚未开放', 'msg'=>'旧提示'], 422);
    contract_same(false, $output['success']);
    contract_same(422, $output['code']);
    contract_same('所选学校尚未开放', $output['message']);
};
$tests['empty standard message falls back to legacy msg'] = function () {
    $output = contract_roundtrip(['success'=>false, 'code'=>400, 'message'=>'  ', 'msg'=>'账号查询失败']);
    contract_same('账号查询失败', $output['message']);
    contract_same('操作失败', contract_roundtrip(['success'=>false, 'code'=>400])['message']);
};
$tests['legacy code 1 normalizes at the inbound boundary'] = function () {
    foreach ([1, '1'] as $code) {
        $output = contract_roundtrip(['code'=>$code, 'msg'=>'获取成功', 'data'=>['school'=>'示例学校']]);
        contract_same(true, $output['success']);
        contract_same(200, $output['code']);
        contract_same('获取成功', $output['message']);
        contract_same(['school'=>'示例学校'], $output['data']);
    }
    contract_same(false, contract_roundtrip(['code'=>0, 'msg'=>'未受理'])['success']);
};
$tests['legacy response also prefers message over msg'] = function () {
    contract_same('学校已停服', contract_roundtrip(['code'=>0, 'message'=>'学校已停服', 'msg'=>'旧提示'])['message']);
};
$tests['pending receipt cannot report successful completion'] = function () {
    foreach ([['pending'=>true], ['data'=>['pending'=>true, 'yid'=>'pj-example']]] as $pending) {
        $output = contract_roundtrip(['success'=>true, 'code'=>200, 'message'=>'原订单正在确认'] + $pending);
        contract_same(false, $output['success']);
        contract_true($output['code'] !== 200);
        contract_same(true, $output['pending']);
        contract_same('原订单正在确认', $output['message']);
    }
};
$tests['conflicting or malformed status remains uncertain'] = function () {
    $bad = [
        ['success'=>true, 'code'=>400], ['success'=>false, 'code'=>200],
        ['success'=>'true', 'code'=>200], ['success'=>1, 'code'=>200],
        ['success'=>true, 'code'=>201], ['success'=>true], ['data'=>[]],
        ['success'=>true, 'code'=>['200']],
    ];
    foreach ($bad as $response) {
        $decoded = contract_decode($response);
        contract_same(true, $decoded['_uncertain'] ?? false, 'malformed status must be uncertain');
        $output = pojie_response($decoded);
        contract_same(false, $output['success']);
        contract_same(true, $output['pending']);
    }
};
$tests['network failure HTTP failure and malformed JSON cannot confirm a write'] = function () {
    foreach ([
        pojie_docking_decode('{bad', 200),
        pojie_docking_decode('null', 200),
        pojie_docking_decode('{"success":true,"code":200}', 200, false),
        pojie_docking_decode('{"success":true,"code":200}', 0),
        pojie_docking_decode('{"success":true,"code":200}', 500),
        pojie_docking_decode('{"success":true,"code":200}', 302),
        pojie_docking_decode('{"code":1}', 400),
    ] as $response) {
        contract_same(true, $response['_uncertain'] ?? false);
        contract_same(false, pojie_response($response)['success']);
    }
};
$tests['internal error details and credentials are absent from public output'] = function () {
    $output = pojie_response(['code'=>0, 'msg'=>'SQLSTATE database connection failed', 'key'=>'example-key',
        'data'=>['password'=>'example-pass', 'nested'=>['token'=>'example-token', 'school'=>'示例学校']]]);
    contract_same('操作失败', $output['message']);
    contract_same(false, isset($output['key']));
    contract_same(['nested'=>['school'=>'示例学校']], $output['data']);
};
$tests['partial refund uses original upstream amount before rebased wallet money'] = function () {
    $row = ['source_amount'=>'0.370368', 'source_cost'=>'0.123456', 'run_times'=>3, 'money'=>'0.9000'];
    contract_same('0.3000', pojie_refund_basis($row, ['amount'=>'0.123456', 'money'=>'0.246912']));
    contract_same('0.3000', pojie_refund_basis($row, ['data'=>['amount'=>'0.123456', 'money'=>'0.246912']]));
    // Actual upstream charge takes precedence over an earlier cost quote.
    $row['source_cost'] = '0.200000';
    contract_same('0.3000', pojie_refund_basis($row, ['amount'=>'0.123456', 'money'=>'0.246912']));
};
$tests['full refund and zero refund never exceed the local paid amount'] = function () {
    $row = ['source_amount'=>'0.370368', 'source_cost'=>'0.123456', 'run_times'=>3, 'money'=>'0.9000'];
    contract_same('0.9000', pojie_refund_basis($row, ['amount'=>'0.370368', 'money'=>'0.740736']));
    contract_same('0.0000', pojie_refund_basis($row, ['amount'=>'0.000000', 'money'=>'3.0000']));
    $partial = pojie_refund_basis($row, ['amount'=>'0.37036799']);
    contract_true(bccomp($partial, $row['money'], 4) <= 0);
    foreach (['0.37036801', '-0.00000001'] as $amount) {
        try { pojie_refund_basis($row, ['amount'=>$amount]); }
        catch (RuntimeException $error) { continue; }
        throw new RuntimeException('out-of-range upstream refund was accepted');
    }
};
$tests['legacy orders fall back to the precise saved unit cost'] = function () {
    $row = ['source_amount'=>'0.00000000', 'source_cost'=>'0.123456', 'run_times'=>3, 'money'=>'0.9000'];
    contract_same('0.3000', pojie_refund_basis($row, ['amount'=>'0.123456', 'money'=>'0.246912']));
    contract_same('0.9000', pojie_refund_basis($row, ['amount'=>'0.370368']));
    unset($row['source_amount']);
    contract_same('0.3000', pojie_refund_basis($row, ['amount'=>'0.123456']));
};
$tests['old Go money-only receipt remains compatible'] = function () {
    $row = ['source_amount'=>'0.370368', 'source_cost'=>'0.123456', 'run_times'=>3, 'money'=>'0.9000'];
    contract_same('0.3000', pojie_refund_basis($row, ['money'=>'0.123456']));
    contract_same('0.3000', pojie_refund_basis($row, ['data'=>['money'=>'0.123456']]));
};
$tests['missing upstream refund basis remains uncertain'] = function () {
    $row = ['source_amount'=>'0.370368', 'source_cost'=>'0.123456', 'run_times'=>3, 'money'=>'0.9000'];
    try { pojie_refund_basis($row, ['data'=>[]]); }
    catch (PojieUncertainException $error) { return; }
    throw new RuntimeException('refund accepted without an upstream refund amount');
};
$tests['refund recovery reads original basis before rebased wallet credit'] = function () {
    $row = ['up_yid'=>'pj-parent-example', 'user'=>'example-student', 'platform'=>'sportworld',
        'source_amount'=>'0.370368', 'source_cost'=>'0.123456', 'run_times'=>3, 'money'=>'0.9000'];
    $detail = ['yid'=>$row['up_yid'], 'user'=>$row['user'], 'platform'=>$row['platform'],
        'submit_state'=>'confirmed', 'refund_state'=>'done', 'status'=>'已退款',
        'refund_basis'=>'0.123456', 'refund_money'=>'0.246912'];
    $GLOBALS['pojie_contract_parent'] = ['code'=>1, 'data'=>$detail];
    contract_same('0.3000', pojie_refund_basis($row, pojie_recover_refund($row)));
    unset($detail['refund_basis']);
    $detail['refund_money'] = '0.123456';
    $GLOBALS['pojie_contract_parent'] = ['code'=>1, 'data'=>$detail];
    contract_same('0.3000', pojie_refund_basis($row, pojie_recover_refund($row)));
    $detail['yid'] = 'pj-other-account';
    $GLOBALS['pojie_contract_parent'] = ['code'=>1, 'data'=>$detail];
    try { pojie_recover_refund($row); }
    catch (PojieUncertainException $error) { unset($GLOBALS['pojie_contract_parent']); return; }
    unset($GLOBALS['pojie_contract_parent']);
    throw new RuntimeException('refund receipt for a different order was accepted');
};
$tests['gateway admin and normal accounts retain order ownership'] = function () {
    $fake = new class {
        public $calls = [];
        function stmt_query($sql, $types, $params) { $this->calls[] = [$sql, $params]; return new stdClass(); }
        function stmt_fetch($cursor) { return null; }
    };
    $GLOBALS['DB'] = $fake;
    foreach ([[['uid'=>42], false], [['uid'=>42], true], [['uid'=>1], true]] as $case) {
        pojie_get_order($case[0], "pj-'example", $case[1]);
        $call = end($fake->calls);
        contract_true(strpos($call[0], 'AND uid=?') !== false, 'account scope retained');
        contract_same(["pj-'example", $case[0]['uid']], $call[1]);
        contract_same(false, strpos($call[0], "pj-'example") !== false, 'ID stays bound');
    }
    unset($GLOBALS['DB']);
};

$tests['pending upstream ticket retains its durable mapping and request reference'] = function () {
    if (!defined('SYS_KEY')) define('SYS_KEY', 'offline-contract-key');
    $GLOBALS['pojie_contract_config'] = ['url'=>'https://example.com/api/v1', 'admin'=>'example-uid', 'token'=>'example-key'];
    $GLOBALS['DB'] = new class {
        function stmt_query($sql, $types, $params) {
            $row = strpos($sql, 'xl_study_pojie_order') !== false ? ['up_yid'=>'pjg-7'] : ['id'=>23];
            return (object)['row'=>$row];
        }
        function stmt_fetch($cursor) { return $cursor->row; }
    };
    $seen = [];
    $GLOBALS['pojie_contract_transport'] = function($action, $input) use (&$seen) {
        contract_same('ticket_submit', $action);
        contract_same('pjg-7', $input['yid']);
        contract_true((bool)preg_match('/^pj-ticket-[a-f0-9]{48}$/D', $input['request_id']));
        $seen[] = $input['request_id'];
        return ['code'=>0,'pending'=>true,'gid'=>9];
    };
    try {
        $ticket = ['id'=>12,'yid'=>'pj-local-example','up_gid'=>'','title'=>'示例反馈'];
        $result = pojie_ticket_forward($ticket, '示例内容', []);
        contract_same(false, $result['ok']);
        contract_same('9', $result['up_gid']);
        pojie_ticket_forward($ticket, '示例内容', []);
        contract_same($seen[0], $seen[1]);
    } finally {
        unset($GLOBALS['DB'], $GLOBALS['pojie_contract_transport']);
        $GLOBALS['pojie_contract_config'] = [];
    }
};

$failed = 0;
foreach ($tests as $name => $test) {
    try { $test(); }
    catch (Throwable $error) {
        $failed++;
        fwrite(STDERR, "FAIL " . $name . ': ' . $error->getMessage() . "\n");
    }
}
fwrite(STDOUT, sprintf("PHP %s: %d/%d offline Pojie contract checks passed.\n", PHP_VERSION, count($tests)-$failed, count($tests)));
exit($failed === 0 ? 0 : 1);
