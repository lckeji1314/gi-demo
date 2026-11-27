"""Offline counterexample for the supplied PHP refund branch.

Runs the actual branch after its order lookup, with fake database writes.
No server, real database, credentials, or network are used. Exit 1 means the
refund safety invariant fails; this is diagnostic evidence, not a suite test.
"""

import argparse
import hashlib
import json
import subprocess
import tempfile
from pathlib import Path


STUBS = r'''<?php
$mode=$argv[1];
$order=['id'=>123,'num'=>17,'cost'=>2.9319,'agg_order_id'=>null,'status'=>'WAITADD','user_id'=>2];
$orderId=123; $orderTable='w_order'; $app=['cac_type'=>'TS']; $dis=5;
$GLOBALS['status']='WAITADD'; $GLOBALS['credit']=0;
function wapi_stmt_exec($sql,$types='',$params=[]){
    if(strpos($sql,"status='WAITREFUND'")!==false) $GLOBALS['status']='WAITREFUND';
    if(strpos($sql,"status='REFUND'")!==false) $GLOBALS['status']='REFUND';
    if(strpos($sql,'money=money+?')!==false){
        if($GLOBALS['mode']==='balance_failure') return false;
        $GLOBALS['credit']+=$params[0];
    }
    return 1;
}
function wlog(...$args){}
function orderToJson(...$args){ return ['status'=>$GLOBALS['status'],'credited'=>$GLOBALS['credit']]; }
'''


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--php", default="C:/Users/LeChuangbb/.codex/tmp/whale-php/php.exe")
    parser.add_argument("--api", type=Path, default=Path("D:/鲸鱼运动九合一套娃对接_20261104/w_api.php"))
    args = parser.parse_args()
    source = args.api.read_text(encoding="utf-8-sig")
    route = source.index("elseif (preg_match('#^/\\w+/\\w+_order/refund$#'")
    start = source.index("            $total_num = intval($order['num']);", route)
    end = source.index('        elseif ($act === "/order/agg_order/sync")', start)
    # Remove only the enclosing route brace, retaining its body unchanged.
    branch = source[start:end].rsplit("        }", 1)[0]
    observations = {}
    with tempfile.TemporaryDirectory(prefix="whale-refund-offline-") as directory:
        probe = Path(directory) / "probe.php"
        probe.write_text(STUBS + branch, encoding="utf-8")
        for mode in ("normal", "balance_failure"):
            run = subprocess.run([args.php, "-n", str(probe), mode], capture_output=True, text=True, encoding="utf-8", check=True)
            response = json.loads(run.stdout)
            observations[mode] = {"code": response["code"], **response["data"]["agg_order"]}
    assert observations["normal"] == {"code": 0, "status": "REFUND", "credited": 2.93}, "Control case changed; reassess probe"
    failed_write = observations["balance_failure"]
    unsafe = failed_write["credited"] == 0 and (failed_write["code"] == 0 or failed_write["status"] == "REFUND")
    print(json.dumps({
        "source_sha256": hashlib.sha256(args.api.read_bytes()).hexdigest(),
        "observations": observations,
        "refund_invariant": "FAIL" if unsafe else "PASS",
    }, ensure_ascii=True, indent=2))
    return 1 if unsafe else 0


if __name__ == "__main__":
    raise SystemExit(main())
