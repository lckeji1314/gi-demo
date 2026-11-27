<script setup lang="ts">
import type { LcStudyCategoryItem } from '@/apis/system/category'
import { Message } from '@arco-design/web-vue'
import { IconCopy } from '@arco-design/web-vue/es/icon'
import { onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { baseAPI as categoryAPI } from '@/apis/system/category'

defineOptions({ name: 'ExtrasApiDoc' })

// 获取当前域名并拼接 /api/v1
const baseUrl = typeof window !== 'undefined' ? `${window.location.origin}/api/v1` : '/api/v1'

const xdjkSnippet = `"lcbb" => "lcbb"`

// 存放四种代码数据
const phpCodeData = ref({
  query: `<?php
if ($type == "lcbb") {
    $data = array("uid" => $a["user"], "key" => $a["pass"], "school" => $school, "user" => $user, "pass" => $pass, "platform" => $noun);
    $dx_rl = $a["url"];
    $dx_url = "$dx_rl/queryCourse";
    $result = get_url($dx_url, $data);
    $result = json_decode($result, true);
    return $result;
}
`,
  order: `<?php
if ($type == "lcbb") {
    $data = array("uid" => $a["user"], "key" => $a["pass"], "platform" => $noun, "school" => $school, "user" => $user, "pass" => $pass, "kcname" => $kcname, "kcid" => $kcid, "config" => $config);
    $uu_rl = $a["url"];
    $uu_url = "$uu_rl/createOrder";
    $result = get_url($uu_url, $data);
    $result = json_decode($result, true);
    if ($result["code"] == 1) {
    $b = array("code" => 1, "msg" => "下单成功" ,"yid" => $result["id"]);
    } else {
    $b = array("code" => -1, "msg" => $result["msg"], );
    }
    return $b;
} 
`,
  progress: `<?php
 if ($type == "lcbb") {
    $uu_rl = $a["url"];
      $uu_url = "$uu_rl/queryOrder"; 
      $data = array("oid" => $d["yid"]);
      $result = get_url($uu_url,$data);
      $result = json_decode($result, true);
    if ($result["code"] == "1") {
        foreach ($result["data"] as $res) {
            $yid = $res["id"];
            $kcname = $res["kcname"];
            $status = $res["status"];
            $process = $res["process"];
            $remarks = $res["remarks"];
            $ksks = $res["examStartTime"];
            $ksjs = $res["examEndTime"];
            $b[] = array("code" => 1, "msg" => "查询成功", "yid" => $yid, "kcname" => $kcname, "user" => $user, "pass" => $pass, "ksks" => $ksks, "ksjs" => $ksjs, "status_text" => $status, "process" => $process, "remarks" => $remarks);
        }
    } else {
        $b[] = array("code" => -1, "msg" => $result["msg"]);
    }
    return $b;
}
`,
  refresh: `<?php
if ($type == "lcbb") {
    $data = array("uid" => $a["user"], "key" => $a["pass"], "oid" => $yid);
    $dx_rl = $a["url"];
    $dx_url = "$dx_rl/refreshOrder";
    $result = get_url($dx_url, $data);
    $result = json_decode($result, true);
    return $result;
}
`,
  getRemarks: `<?php
if ($type == "lcbb") {
    $data = array("uid" => $a["user"], "key" => $a["pass"], "cid" => $cid);
    $dx_rl = $a["url"];
    $dx_url = "$dx_rl/getRemarks";
    $result = get_url($dx_url, $data);
    $result = json_decode($result, true);
    if ($result["code"] == 1) {
        $remarks = $result["remarks"];
        return array("code" => 1, "remarks" => $remarks);
    } else {
        return array("code" => -1, "msg" => $result["msg"]);
    }
}
`
})

const copyText = async (text: string) => {
  try {
    await navigator.clipboard.writeText(text)
    Message.success('已复制到剪贴板')
  } catch {
    Message.error('复制失败')
  }
}

const copyPath = async (path: string) => {
  try {
    await navigator.clipboard.writeText(path)
    Message.success('路径已复制')
  } catch {
    Message.error('复制失败，请手动复制')
  }
}

// ---- 分类功能开关：改密/暂停/普通日志接口下自动展示支持的分类 ----
// 接口 id -> 分类功能开关字段，用于筛选出「支持该功能」的分类名称
const apiCategoryFlagMap: Record<string, keyof LcStudyCategoryItem> = {
  updatePassword: 'can_modify_pwd',
  pauseOrder: 'can_pause_order',
  queryLog: 'can_view_log'
}
// 龙龙流式日志固定限定龙龙商品，不受分类功能开关影响。
const apiFixedCategoryNames: Record<string, string[]> = {
  queryLogStream: ['龙龙商品']
}
// 仅展示已上架（status=1）分类，与对接方通过 getFenleiList 拿到的口径一致
const categories = ref<LcStudyCategoryItem[]>([])
const categoriesLoaded = ref(false)

// 返回支持指定接口功能的分类名称列表
const supportedCategoryNames = (apiId: string): string[] => {
  if (apiFixedCategoryNames[apiId]) return apiFixedCategoryNames[apiId]
  const flag = apiCategoryFlagMap[apiId]
  if (!flag) return []
  return categories.value.filter((c) => Number(c[flag]) === 1).map((c) => c.name)
}

const fetchCategories = async () => {
  try {
    const res = await categoryAPI.getList({ status: 1, pageSize: 999 })
    const resData = res?.data as any
    const records = Array.isArray(resData) ? resData : (resData?.records ?? [])
    categories.value = (records as LcStudyCategoryItem[]).filter((c) => Number(c.status) === 1)
  } catch {
    categories.value = []
  } finally {
    categoriesLoaded.value = true
  }
}

onMounted(fetchCategories)

// ---- API 文档数据结构 ----
const apiList = ref([
  {
    id: 'queryCourse',
    method: 'POST',
    title: '查课接口',
    path: '/queryCourse',
    alertText: '',
    alertType: 'info',
    params: [
      {
        name: 'uid',
        type: 'string',
        required: true,
        desc: '平台对接UID',
        example: 'dadfra4525'
      },
      {
        name: 'key',
        type: 'string',
        required: true,
        desc: '平台对接KEY',
        example: 'abcdef123456'
      },
      {
        name: 'school',
        type: 'string',
        required: true,
        desc: '学校标识',
        example: '默认自动识别'
      },
      {
        name: 'user',
        type: 'string',
        required: true,
        desc: '用户账号',
        example: '18888888888'
      },
      {
        name: 'pass',
        type: 'string',
        required: true,
        desc: '用户密码',
        example: 'pass123'
      },
      {
        name: 'platform',
        type: 'string',
        required: true,
        desc: '平台标识CID',
        example: '12'
      }
    ],
    response: `{
  "code": 1,
  "msg": "查询成功",
  "data": [
    {
      "id": "KC2024001",
      "name": "大学英语（一）",
    },
    {
      "id": "KC2024002",
      "name": "高等数学",
    }
  ]
}`
  },
  {
    id: 'createOrder',
    method: 'POST',
    title: '下单接口',
    path: '/createOrder',
    alertText:
      `下单成功会返回id，保存此id为yid可实现高效不会串进度的同步。

备注参数统一通过 config 传 JSON 字符串，不要把商品返回的 remarks 原样传给 config。正确做法是按 remarks 里每一项的 value 组装对象。

第一种：select 使用 option_items 时，选中的值要传 flag_id，不传 label。
例如 remarks 里有 option_items: [{ label: "仅必修", flag_id: 4 }, { label: "不满分", flag_id: 6 }]，下单传：
config={"remark":[4,6],"score":"95","duration":"2","period":"7"}

第二种：select 使用 options 时，选中的值直接传选项文字。
例如 options: ["不做考试","允许重做低分作业","不做互动分"]，下单传：
config={"remark":["不做考试","不做互动分"],"proxyIp":"北京"}

multiple=true 传数组，multiple=false 传单个值；input 类型直接传输入内容。`,
    alertType: 'info',
    params: [
      {
        name: 'uid',
        type: 'string',
        required: true,
        desc: '平台对接UID',
        example: 'dadfra4525'
      },
      {
        name: 'key',
        type: 'string',
        required: true,
        desc: '平台对接KEY',
        example: 'abcdef123456'
      },
      {
        name: 'platform',
        type: 'string',
        required: true,
        desc: '平台标识CID',
        example: '12'
      },
      {
        name: 'school',
        type: 'string',
        required: true,
        desc: '学校标识',
        example: '默认自动识别'
      },
      {
        name: 'user',
        type: 'string',
        required: true,
        desc: '用户账号',
        example: '18888888888'
      },
      {
        name: 'pass',
        type: 'string',
        required: true,
        desc: '用户密码',
        example: 'pass123'
      },
      {
        name: 'kcname',
        type: 'string',
        required: true,
        desc: '课程名称',
        example: '大学英语（一）'
      },
      {
        name: 'kcid',
        type: 'string',
        required: false,
        desc: '课程ID',
        example: 'KC2024001'
      },
      {
        name: 'config',
        type: 'string',
        required: false,
        desc: '备注配置（JSON字符串）。按商品 remarks 中的 value 组装对象；option_items 类型传 flag_id，options 类型传选项文字。',
        example: '{"remark":[4,6],"score":"95"}'
      }
    ],
    response: `{
  "code": 1,
  "msg": "下单成功",
  "id": "202608081234567890"
}`
  },
  {
    id: 'queryOrder',
    method: 'POST',
    title: '查单接口',
    path: '/queryOrder',
    alertText:
      'oid 和 username 至少传一个；同时传入时以 oid 为准。username 查询会返回该账号下的全部订单，不拉取进度。',
    alertType: 'info',
    params: [
      {
        name: 'oid',
        type: 'string',
        required: false,
        desc: '订单ID，即下单时返回的 yid。与 username 同时传入时优先使用 oid',
        example: '202608081234567890'
      },
      {
        name: 'username',
        type: 'string',
        required: false,
        desc: '订单账号。单独传入时返回该账号下的全部订单；与 oid 同时传入时不会生效',
        example: '18888888888'
      }
    ],
    response: `{
  "code": 1,
  "msg": "查询成功",
  "data": [
    {
      "remarks": "进行到第三单元",
      "id": "5646324234572448",
      "ptname": "",
      "school": "1",
      "user": "18888888888",
      "pass": "pass1234",
      "examStartTime": "-",
      "status": "进行中",
      "kcname": "高等数学",
      "addtime": "",
      "examEndTime": "",
      "process": "NaN%"
    }
  ]
}`
  },
  {
    id: 'queryOrderBatch',
    method: 'POST',
    title: '批量进度接口',
    path: '/queryOrderBatch',
    alertText:
      `一次性拉取你名下订单的进度快照，用于对接方全量/增量同步。直接读取本地订单库，不会逐单回源上游，因此可高频、低成本地轮询整表。

游标翻页：首次请求不传 cursor；之后把上一次返回的 next_cursor 原样回传，循环拉取，直到 has_more=false（此时 next_cursor 为空字符串）即代表已同步到最后一页。结果按订单 id 倒序返回，每页最多 limit（当前为 1000）条。

限流：每个对接账号每秒最多请求 1 次。触发限流或上一批仍在处理时，接口仍以 HTTP 200 返回，但 code=0 并带 retry_after（秒）与 limit 字段，请按 retry_after 间隔后再重试，不要并发多开。

data 中每条的 id 即订单 oid（可作为查单/补刷/工单等接口的 oid）；remarks 为该订单的进度备注文本。若需要单个订单的实时进度，请改用查单接口（queryOrder 传 oid，会回源并带 1 分钟缓存）。`,
    alertType: 'success',
    params: [
      {
        name: 'uid',
        type: 'string',
        required: true,
        desc: '平台对接UID',
        example: 'dadfra4525'
      },
      {
        name: 'key',
        type: 'string',
        required: true,
        desc: '平台对接KEY',
        example: 'abcdef123456'
      },
      {
        name: 'cursor',
        type: 'string',
        required: false,
        desc: '翻页游标。首次不传；后续传上一次返回的 next_cursor 继续下一页，直到 has_more=false',
        example: '202608081234567890'
      }
    ],
    response: `{
  "code": 1,
  "msg": "查询成功",
  "data": [
    {
      "id": "202608081234567890",
      "ptname": "",
      "school": "1",
      "user": "18888888888",
      "pass": "pass1234",
      "kcname": "高等数学",
      "addtime": "2026-08-08 12:34:56",
      "examStartTime": "",
      "examEndTime": "",
      "status": "进行中",
      "process": "50%",
      "remarks": "进行到第三单元"
    }
  ],
  "count": 1,
  "limit": 1000,
  "has_more": false,
  "next_cursor": ""
}`
  },
  {
    id: 'refreshOrder',
    method: 'POST',
    title: '补刷接口',
    path: '/refreshOrder',
    alertText: '',
    alertType: 'info',
    params: [
      {
        name: 'uid',
        type: 'string',
        required: true,
        desc: '平台对接UID',
        example: 'dadfra4525'
      },
      {
        name: 'key',
        type: 'string',
        required: true,
        desc: '平台对接KEY',
        example: 'abcdef123456'
      },
      {
        name: 'oid',
        type: 'string',
        required: true,
        desc: '订单ID，即下单时返回的yid',
        example: '202608081234567890'
      }
    ],
    response: `{
  "code": 1,
  "msg": "补刷任务已触发",
}`
  },
  {
    id: 'getClassList',
    method: 'POST',
    title: '获取课程接口',
    path: '/getClassList',
    alertText:
      '返回的remarks是可以备注的项目。\n有能力者可以自行开发，前端自动显示备注然后下单传过来，所有的备注都通过config传备注。',
    alertType: 'info',
    params: [
      {
        name: 'uid',
        type: 'string',
        required: true,
        desc: '平台对接UID',
        example: 'dadfra4525'
      },
      {
        name: 'key',
        type: 'string',
        required: true,
        desc: '平台对接KEY',
        example: 'abcdef123456'
      },
      {
        name: 'fenlei',
        type: 'string',
        required: false,
        desc: '分类值，可用于获取指定分类的商品',
        example: '1'
      }
    ],
    response: `{
  "code": 1,
  "msg": "查询成功",
  "data": {
    "content": "仅处理考试，部分分校介入人脸需要双端验证，请优先下柠檬文才",
    "sort": 10,
    "price":  0.88,
    "cid": 178,
    "fenlei": "9",
    "name": "【龙龙】柠檬文才网页考试",
    "remarks": "[{\\"value\\":\\"remark\\",\\"options\\":[\\"考试长保存\\"],\\"multiple\\":true,\\"required\\":false,\\"type\\":\\"select\\",\\"label\\":\\"备注选项\\"},{\\"label\\":\\"代理IP\\",\\"multiple\\":false,\\"options\\":[\\"北京\\",\\"天津\\",\\"上海\\",\\"重庆\\",\\"安徽\\",\\"福建\\",\\"广东\\",\\"广西\\",\\"贵州\\",\\"甘肃\\",\\"河北\\",\\"河南\\",\\"湖北\\",\\"湖南\\",\\"海南\\",\\"黑龙江\\",\\"江苏\\",\\"江西\\",\\"吉林\\",\\"辽宁\\",\\"内蒙古\\",\\"宁夏\\",\\"青海\\",\\"山东\\",\\"山西\\",\\"四川\\",\\"陕西\\",\\"新疆\\",\\"西藏\\",\\"云南\\",\\"浙江\\"],\\"required\\":false,\\"type\\":\\"select\\",\\"value\\":\\"proxyIp\\"}]"
  }
}`
  },
  {
    id: 'getFenleiList',
    method: 'POST',
    title: '获取分类',
    path: '/getFenleiList',
    alertText:
      '每个分类会返回该分类支持的功能项开关（1=支持，0=不支持）：can_modify_pwd 改密、can_view_log 日志、can_pause_order 暂停、set_cycle 周期、set_score 分数、set_duration 时长。\n该分类下自动上新或更新的商品会继承这些开关，前端可据此显示对应操作入口。',
    alertType: 'success',
    params: [
      {
        name: 'uid',
        type: 'string',
        required: true,
        desc: '平台对接UID',
        example: 'dadfra4525'
      },
      {
        name: 'key',
        type: 'string',
        required: true,
        desc: '平台对接KEY',
        example: 'abcdef123456'
      }
    ],
    response: `{
  "code": 1,
  "msg": "查询成功",
  "data": [
    {
      "id": "12",
      "name": "噗噗商品",
      "can_modify_pwd": 1,
      "can_view_log": 1,
      "can_pause_order": 0,
      "set_cycle": 0,
      "set_score": 0,
      "set_duration": 0
    }
  ]
}`
  },
  {
    id: 'pauseOrder',
    method: 'POST',
    title: '暂停接口',
    path: '/pauseOrder',
    alertText: '',
    alertType: 'info',
    params: [
      {
        name: 'uid',
        type: 'string',
        required: true,
        desc: '平台对接UID',
        example: 'dadfra4525'
      },
      {
        name: 'key',
        type: 'string',
        required: true,
        desc: '平台对接KEY',
        example: 'abcdef123456'
      },
      {
        name: 'oid',
        type: 'string',
        required: true,
        desc: '订单ID，即下单时返回的yid',
        example: '202608081234567890'
      }
    ],
    response: `{
  "code": 1,
  "msg": "暂停成功",
}`
  },
  {
    id: 'updatePassword',
    method: 'POST',
    title: '改密接口',
    path: '/updatePassword',
    alertText: '',
    alertType: 'info',
    params: [
      {
        name: 'uid',
        type: 'string',
        required: true,
        desc: '平台对接UID',
        example: 'dadfra4525'
      },
      {
        name: 'key',
        type: 'string',
        required: true,
        desc: '平台对接KEY',
        example: 'abcdef123456'
      },
      {
        name: 'oid',
        type: 'string',
        required: true,
        desc: '订单ID，即下单时返回的yid',
        example: '202608081234567890'
      },
      {
        name: 'password',
        type: 'string',
        required: true,
        desc: '新密码',
        example: '202608081234567890'
      }
    ],
    response: `{
  "code": 1,
  "msg": "修改成功",
}`
  },
  {
    id: 'editOrder',
    method: 'POST',
    title: '订单修改接口',
    path: '/editOrder',
    alertText:
      '仅龙龙商品支持。remarks、city、config 采用三态语义：不传该字段=不修改，传空字符串=清空，传值=设置。password 非空时才会修改。autoReorder=true 时会将订单重置为待处理并自动补单。\n\n备注（remarks）多个用英文逗号隔开；config 为高级自定义选项的 JSON 字符串（如考试码、答题用时等）。可修改项由商品 remarks 结构决定，请先通过获取课程接口拿到该商品的 remarks 定义。',
    alertType: 'info',
    params: [
      {
        name: 'uid',
        type: 'string',
        required: true,
        desc: '平台对接UID',
        example: 'dadfra4525'
      },
      {
        name: 'key',
        type: 'string',
        required: true,
        desc: '平台对接KEY',
        example: 'abcdef123456'
      },
      {
        name: 'oid',
        type: 'string',
        required: true,
        desc: '订单ID，即下单时返回的yid',
        example: '202608081234567890'
      },
      {
        name: 'remarks',
        type: 'string',
        required: false,
        desc: '备注（多个用英文逗号隔开）。不传=不修改，传空字符串=清空',
        example: '不做考试,不做互动分'
      },
      {
        name: 'city',
        type: 'string',
        required: false,
        desc: '代理IP所在城市。不传=不修改，传空字符串=清空',
        example: '北京'
      },
      {
        name: 'config',
        type: 'string',
        required: false,
        desc: '高级自定义选项 JSON 字符串（考试码、答题用时等）。不传=不修改，传空字符串=清空',
        example: '{"examCode":"ABC123"}'
      },
      {
        name: 'password',
        type: 'string',
        required: false,
        desc: '新密码。非空时才会修改，留空则不修改',
        example: 'newpwd123'
      },
      {
        name: 'autoReorder',
        type: 'boolean',
        required: false,
        desc: '是否自动补单。true 时将订单重置为待处理状态并重新入队',
        example: 'false'
      }
    ],
    response: `{
  "code": 1,
  "msg": "修改成功",
}`
  },
  {
    id: 'queryLogStream',
    method: 'GET',
    title: '龙龙日志接口',
    path: '/queryLogStream',
    alertText:
      '前端页面进行适配推荐使用EventSource，可以参考：https://blog.csdn.net/qq_42978535/article/details/142670351',
    alertType: 'info',
    params: [
      {
        name: 'oid',
        type: 'string',
        required: true,
        desc: '订单ID，即下单时返回的yid',
        example: '202608081234567890'
      }
    ],
    response: ``
  },
  {
    id: 'queryLocalLogStream',
    method: 'GET',
    title: '本站订单日志接口（SSE）',
    path: '/queryLocalLogStream',
    alertText: '读取本站保存的订单操作日志，不会请求上游货源。uid、key、oid 通过 Query 参数传入，且必须符合对接 IP 白名单。普通账号只能查询自己的订单；管理员可查询所有订单。返回 text/event-stream：connected 表示连接成功，message 的 data 为 {"entries":[...]}，包含 id、timestamp、level、orderId、message。断线续传可传 since_id 或 Last-Event-ID。',
    alertType: 'info',
    params: [
      {
        name: 'uid',
        type: 'string',
        required: true,
        desc: '平台对接UID',
        example: 'dadfra4525'
      },
      {
        name: 'key',
        type: 'string',
        required: true,
        desc: '平台对接KEY',
        example: 'abcdef123456'
      },
      {
        name: 'oid',
        type: 'string',
        required: true,
        desc: '本站订单号',
        example: '202608081234567890'
      }
    ],
    response: `event: connected\ndata: {"connected":true,"last_id":0}\n\nid: 12\nevent: message\ndata: {"entries":[{"id":12,"timestamp":"2026-10-16 12:30:00","level":"INFO","orderId":"202608081234567890","message":"订单处理成功"}]}\n\n`
  },
  {
    id: 'queryLog',
    method: 'POST',
    title: '普通日志接口',
    path: '/queryLog',
    alertText: '',
    alertType: 'info',
    params: [
      {
        name: 'uid',
        type: 'string',
        required: true,
        desc: '平台对接UID',
        example: 'dadfra4525'
      },
      {
        name: 'key',
        type: 'string',
        required: true,
        desc: '平台对接KEY',
        example: 'abcdef123456'
      },
      {
        name: 'oid',
        type: 'string',
        required: true,
        desc: '订单ID，即下单时返回的yid',
        example: '202608081234567890'
      }
    ],
    response: `{
  "code": 1,
  "msg": "查询成功",
  "data": [
  {
    "content": "2026-04-02 23:27:57",
    "time": "已修复，请重新尝试播放",
  },
  {
    "content": "失败 - 课程未激活，请激活后重刷。",
    "time": "2026-04-02 23:26:59",
  }
    ]
}`
  },
  {
    id: 'feedback',
    method: 'POST',
    title: '提交工单反馈',
    path: '/feedback',
    alertText:
      '工单提交成功后，会返回gid，保存此gid即可查工单详情回复。\n注意：该订单若存在未回复的工单（status=0），则系统会拦截并禁止重复提交。',
    alertType: 'info',
    params: [
      {
        name: 'uid',
        type: 'string',
        required: true,
        desc: '平台对接UID',
        example: 'dadfra4525'
      },
      {
        name: 'key',
        type: 'string',
        required: true,
        desc: '平台对接KEY',
        example: 'abcdef123456'
      },
      {
        name: 'oid',
        type: 'string',
        required: true,
        desc: '订单 ID，即订单表中的 oid 字段',
        example: '202608081234567890'
      },
      {
        name: 'content',
        type: 'string',
        required: true,
        desc: '工单反馈内容',
        example: '网课视频无法播放'
      },
      {
        name: 'type',
        type: 'string',
        required: false,
        desc: '工单类型标题。为空时自默认为网课订单，传入具体值时直接作为 title',
        example: '鲸鱼订单 / 杀手运动'
      }
    ],
    response: `{
  "code": 1,
  "msg": "提交成功",
  "gid": "202608081234567890"
}`
  },
  {
    id: 'getFeedback',
    method: 'POST',
    title: '获取工单详情',
    path: '/getFeedback',
    alertText:
      'status 状态：\n0 - 待回复（工单同步成功，等待处理）\n1 - 已回复（工单已有明确的 answer 内容）',
    alertType: 'success',
    params: [
      {
        name: 'uid',
        type: 'string',
        required: true,
        desc: '平台对接UID',
        example: 'dadfra4525'
      },
      {
        name: 'key',
        type: 'string',
        required: true,
        desc: '平台对接KEY',
        example: 'abcdef123456'
      },
      {
        name: 'gid',
        type: 'string',
        required: true,
        desc: '工单 ID，即提交工单时返回的 gid',
        example: '202608081234567890'
      }
    ],
    response: `{
  "code": 1,
  "msg": "查询成功",
  "data": {
    "content": "网课视频无法播放",
    "answer": "已修复，请重新尝试播放",
    "status": 1
  }
}`
  },
  {
    id: 'getBalance',
    method: 'POST',
    title: '获取余额接口',
    path: '/getBalance',
    alertText:
      '',
    alertType: 'success',
    params: [
      {
        name: 'uid',
        type: 'string',
        required: true,
        desc: '平台对接UID',
        example: 'dadfra4525'
      },
      {
        name: 'key',
        type: 'string',
        required: true,
        desc: '平台对接KEY',
        example: 'abcdef123456'
      }
    ],
    response: `{
  "code": 1,
  "msg": "查询成功",
  "money": "100.0000"
}`
  },
  {
    id: 'getRemarks',
    method: 'POST',
    title: '获取项目备注接口',
    path: '/getRemarks',
    alertText:
      `返回指定商品的 remarks 配置项，是对接方在下单前动态渲染「附加选项」表单的依据。本接口按 cid 读取商品缓存并返回其 remarks 字段（JSON 字符串）。

【调用时机与 CID 映射】
用户在你站点选中商品后，先走你自己的商品详情流程（传本站商品的 cid）；你的后端据此把本站 CID 映射到对应的对接 CID（即本平台商品的 cid，也是下单接口 platform 传的值），再用该对接 CID 调用本接口取回 remarks。若你已在获取课程 / 获取商品详情时拿到了 remarks，可直接复用，不必重复调用。

【remarks 结构与表单渲染】（与下单页 /order/course-submit 的处理保持一致）
remarks 解析后是字段数组，每项形如：
{"type":"select","label":"备注选项","value":"remark","multiple":true,"required":false,"options":["不做考试"],"option_items":[{"label":"仅必修","flag_id":4}]}
· type=select 且含 option_items：渲染下拉，选中值取 flag_id（不是 label）；
· type=select 且含 options：渲染下拉，选中值直接取选项文字；
· type=input：渲染输入框，取用户输入文本；
· multiple=true 收集为数组，multiple=false 收集为单值；required=true 的项下单前需做必填校验。

【为空或非合法 JSON 时：直接渲染】
若 remarks 为空字符串，或 JSON 解析失败，则不要生成表单、也不要报错中断，按纯文本/富文本原样展示即可（作为商品说明呈现）。

【下单：新建备注字段并通过 config 传递】
建议在表单状态里新建一个专门的字段保存这些备注选项（对象键为各项的 value，值为用户所选），下单时将该对象 JSON.stringify 后作为下单接口的 config 参数传入。后端会把 config 原样写入订单备注 ddremark。config 的具体组装规则详见「下单接口」。`,
    alertType: 'info',
    params: [
      {
        name: 'uid',
        type: 'string',
        required: true,
        desc: '平台对接UID',
        example: 'dadfra4525'
      },
      {
        name: 'key',
        type: 'string',
        required: true,
        desc: '平台对接KEY',
        example: 'abcdef123456'
      },
      {
        name: 'cid',
        type: 'string',
        required: true,
        desc: '商品ID（课程CID）',
        example: '178'
      }
    ],
    response: `{
  "code": 1,
  "msg": "查询成功",
  "remarks": "[{\\"value\\":\\"remark\\",\\"options\\":[\\"考试长保存\\"],\\"multiple\\":true,\\"required\\":false,\\"type\\":\\"select\\",\\"label\\":\\"备注选项\\"},{\\"label\\":\\"代理IP\\",\\"multiple\\":false,\\"options\\":[\\"北京\\",\\"天津\\",\\"上海\\"],\\"required\\":false,\\"type\\":\\"select\\",\\"value\\":\\"proxyIp\\"}]"
}`
  }
])

// ---- Markdown 导出（供 AI 大模型阅读/适配接口）----
// 转义单元格内容：换行折叠为空格，竖线转义，避免破坏表格
const mdCell = (val: unknown) => String(val ?? '').replace(/\r?\n/g, ' ').replace(/\|/g, '\\|').trim()

const apiToMarkdown = (api: (typeof apiList.value)[number]) => {
  const lines: string[] = []
  lines.push(`## ${api.title}`)
  lines.push('')
  lines.push(`- 请求方式：${api.method}`)
  lines.push(`- 接口地址：\`${api.method} ${baseUrl}${api.path}\``)
  lines.push(`- 提交格式：${api.method === 'GET' ? 'Query 参数' : 'x-www-form-urlencoded 表单'}`)
  lines.push('')
  lines.push('### 请求参数')
  lines.push('')
  if (api.params.length) {
    lines.push('| 参数名 | 类型 | 是否必传 | 说明 | 示例值 |')
    lines.push('| --- | --- | --- | --- | --- |')
    for (const p of api.params) {
      lines.push(`| ${mdCell(p.name)} | ${mdCell(p.type)} | ${p.required ? '必传' : '非必传'} | ${mdCell(p.desc)} | ${mdCell(p.example)} |`)
    }
  } else {
    lines.push('无')
  }
  lines.push('')
  if (api.alertText) {
    lines.push('### 说明')
    lines.push('')
    lines.push(String(api.alertText).trim())
    lines.push('')
  }
  if (apiFixedCategoryNames[api.id] || apiCategoryFlagMap[api.id]) {
    const names = supportedCategoryNames(api.id)
    if (names.length) {
      lines.push('### 支持该功能的分类')
      lines.push('')
      lines.push(names.join('、'))
      lines.push('')
    }
  }
  lines.push('### 返回示例')
  lines.push('')
  lines.push('```json')
  lines.push(api.response || '')
  lines.push('```')
  return lines.join('\n')
}

const copyApiMarkdown = (api: (typeof apiList.value)[number]) => copyText(apiToMarkdown(api))

const copyAllMarkdown = () => {
  const parts: string[] = [
    '# 对接接口文档',
    '',
    `对接地址（Base URL）：\`${baseUrl}\``,
    '',
    '除特殊说明外，所有 POST 接口均需在表单参数中携带 uid、key 进行鉴权；接口以 HTTP 200 返回，业务成败以响应体的 code 字段为准（1 成功，其余为失败并附 msg）。',
    ''
  ]
  for (const api of apiList.value) {
    parts.push(apiToMarkdown(api), '', '---', '')
  }
  copyText(parts.join('\n'))
}

// ---- 在线调试 ----
const CREDS_STORAGE_KEY = 'api-doc-debug-creds'
const debugCreds = reactive({ uid: '', key: '' })
try {
  Object.assign(debugCreds, JSON.parse(localStorage.getItem(CREDS_STORAGE_KEY) || '{}'))
} catch {}
watch(debugCreds, (v) => localStorage.setItem(CREDS_STORAGE_KEY, JSON.stringify(v)))

interface TryState {
  values: Record<string, string>
  sending: boolean
  status: string
  duration: number
  response: string
  streaming: boolean
  streamLogs: string
}

const tryStates = reactive<Record<string, TryState>>({})
for (const api of apiList.value) {
  tryStates[api.id] = {
    values: {},
    sending: false,
    status: '',
    duration: 0,
    response: '',
    streaming: false,
    streamLogs: ''
  }
}

// uid/key 输入为空时回退到全局调试凭据
const resolveParamValue = (name: string, value: string) => {
  if (value) return value
  if (name === 'uid') return debugCreds.uid
  if (name === 'key') return debugCreds.key
  return ''
}

const fillExample = (api: (typeof apiList.value)[number]) => {
  const st = tryStates[api.id]
  for (const p of api.params) {
    st.values[p.name] = resolveParamValue(p.name, '') || p.example
  }
}

const isSSEApi = (apiId: string) => apiId === 'queryLogStream' || apiId === 'queryLocalLogStream'

const prettyJSON = (text: string) => {
  try {
    return JSON.stringify(JSON.parse(text), null, 2)
  } catch {
    return text
  }
}

const doRequest = async (method: string, url: string, entries: [string, string][], format: 'form' | 'json') => {
  const start = performance.now()
  let resp: Response
  if (method === 'GET') {
    const qs = new URLSearchParams(entries).toString()
    resp = await fetch(qs ? `${url}?${qs}` : url)
  } else if (format === 'json') {
    resp = await fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(Object.fromEntries(entries))
    })
  } else {
    resp = await fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
      body: new URLSearchParams(entries).toString()
    })
  }
  return {
    status: String(resp.status),
    duration: Math.round(performance.now() - start),
    body: prettyJSON(await resp.text()) || '(空响应)'
  }
}

const sendRequest = async (api: (typeof apiList.value)[number]) => {
  const st = tryStates[api.id]
  const entries: [string, string][] = []
  for (const p of api.params) {
    const v = resolveParamValue(p.name, (st.values[p.name] || '').trim())
    if (v !== '') entries.push([p.name, v])
  }
  // 所有 POST 接口都要求 uid+key 鉴权，参数表未列出时自动补上调试凭据（如查单接口）
  if (api.method === 'POST') {
    for (const name of ['uid', 'key'] as const) {
      if (!entries.some(([k]) => k === name) && debugCreds[name]) {
        entries.push([name, debugCreds[name]])
      }
    }
  }
  st.sending = true
  try {
    const res = await doRequest(api.method, `${baseUrl}${api.path}`, entries, 'form')
    st.status = res.status
    st.duration = res.duration
    st.response = res.body
  } catch (e) {
    st.status = 'ERR'
    st.response = e instanceof Error ? e.message : String(e)
  } finally {
    st.sending = false
  }
}

// ---- SSE 日志流调试（queryLogStream）----
const streamSources: Record<string, EventSource> = {}

const stopStream = (id: string) => {
  streamSources[id]?.close()
  delete streamSources[id]
  if (tryStates[id]) tryStates[id].streaming = false
}

const startStream = (api: (typeof apiList.value)[number]) => {
  const st = tryStates[api.id]
  const params = new URLSearchParams()
  for (const param of api.params) {
    const value = resolveParamValue(param.name, (st.values[param.name] || '').trim())
    if (param.required && !value) {
      Message.warning(`请先填写 ${param.name}`)
      return
    }
    if (value) params.set(param.name, value)
  }
  stopStream(api.id)
  st.streamLogs = ''
  st.streaming = true
  const es = new EventSource(`${baseUrl}${api.path}?${params.toString()}`)
  const appendEvent = (type: string, data: string, id = '') => {
    st.streamLogs += `${id ? `id: ${id}\n` : ''}event: ${type}\ndata: ${data}\n\n`
  }
  es.onmessage = (e) => {
    if (api.id === 'queryLogStream') st.streamLogs += `${e.data}\n`
    else appendEvent('message', e.data, e.lastEventId)
  }
  if (api.id === 'queryLocalLogStream') {
    es.addEventListener('connected', (e) => appendEvent('connected', (e as MessageEvent).data))
    es.addEventListener('error', (e) => {
      const message = (e as MessageEvent).data
      if (message) appendEvent('error', message)
    })
  }
  es.onerror = () => {
    if (api.id === 'queryLogStream') {
      st.streamLogs += '--- 连接已断开 ---\n'
      stopStream(api.id)
    } else {
      st.streamLogs += '--- 连接中断，浏览器会自动重连 ---\n'
    }
  }
  streamSources[api.id] = es
}

onBeforeUnmount(() => {
  Object.keys(streamSources).forEach((id) => stopStream(id))
})

</script>

<template>
  <GiPageLayout margin>
    <div class="scroll-container">
      <div class="api-doc-wrapper">
<div class="simple-base-url">
          <span>对接地址：</span>
          <code>{{ baseUrl }}</code>
          <a-tooltip content="点击复制" position="right">
            <IconCopy class="copy-icon" @click="copyText(baseUrl)" />
          </a-tooltip>
          <a-tooltip content="复制全部接口的 Markdown 文档，可直接粘贴给 AI 大模型阅读并生成对接代码" position="top">
            <a-button type="outline" size="small" class="copy-all-md-btn" @click="copyAllMarkdown">
              <template #icon><IconCopy /></template>
              复制全部 Markdown
            </a-button>
          </a-tooltip>
        </div>

        <div class="debug-creds-bar">
          <span class="creds-label">调试凭据：</span>
          <a-input v-model="debugCreds.uid" placeholder="对接UID（自动填充到各接口）" allow-clear class="creds-input" />
          <a-input-password v-model="debugCreds.key" placeholder="对接KEY" allow-clear class="creds-input" />
          <span class="creds-tip">仅保存在本机浏览器，接口调试时 uid/key 留空则自动使用此处的值</span>
        </div>

        <a-collapse :bordered="false" expand-icon-position="right" class="api-collapse">
          <a-collapse-item key="php29" class="api-item-card">
            <template #header>
              <div class="api-header-content">
                <div class="header-left">
                  <a-tag color="orange" class="method-tag">PHP</a-tag>
                  <span class="api-title">29系统对接代码</span>
                </div>
              </div>
            </template>

            <div class="php-doc-body">
              <a-alert type="warning" class="hints-alert">
                <template #title>接入说明</template>
                <div>请将此标识添加到 <code>xdjk.php</code> 中：</div>
                <div class="djk-tag-row" @click="copyText(xdjkSnippet)">
                  <code class="djk-tag">{{ xdjkSnippet }}</code>
                  <IconCopy class="copy-icon" />
                </div>
              </a-alert>

              <div class="php-codes-list">
                <div class="php-code-item">
                  <div class="php-code-header">
                    <span class="php-code-label">查课代码</span>
                    <a-button type="text" size="small" @click="copyText(phpCodeData.query)">
                      <template #icon><IconCopy /></template>
                      复制
                    </a-button>
                  </div>
                  <GiCodeView class="php-code-block" type="php" :code-json="phpCodeData.query" />
                </div>

                <div class="php-code-item">
                  <div class="php-code-header">
                    <span class="php-code-label">下单代码</span>
                    <a-button type="text" size="small" @click="copyText(phpCodeData.order)">
                      <template #icon><IconCopy /></template>
                      复制
                    </a-button>
                  </div>
                  <GiCodeView class="php-code-block" type="php" :code-json="phpCodeData.order" />
                </div>

                <div class="php-code-item">
                  <div class="php-code-header">
                    <span class="php-code-label">进度代码</span>
                    <a-button type="text" size="small" @click="copyText(phpCodeData.progress)">
                      <template #icon><IconCopy /></template>
                      复制
                    </a-button>
                  </div>
                  <GiCodeView class="php-code-block" type="php" :code-json="phpCodeData.progress" />
                </div>

                <div class="php-code-item">
                  <div class="php-code-header">
                    <span class="php-code-label">补刷代码</span>
                    <a-button type="text" size="small" @click="copyText(phpCodeData.refresh)">
                      <template #icon><IconCopy /></template>
                      复制
                    </a-button>
                  </div>
                  <GiCodeView class="php-code-block" type="php" :code-json="phpCodeData.refresh" />
                </div>
              </div>
            </div>
          </a-collapse-item>

          <a-collapse-item
            v-for="api in apiList"
            :key="api.id"
            class="api-item-card"
          >
            <template #header>
              <div class="api-header-content">
                <div class="header-left">
                  <a-tag :color="api.method === 'POST' ? 'green' : 'blue'" class="method-tag">
                    {{ api.method }}
                  </a-tag>
                  <span class="api-title">{{ api.title }}</span>
                </div>
                <div class="header-right">
                  <span class="api-path">{{ api.path }}</span>
                </div>
              </div>
            </template>

            <div class="api-detail-content">
              <div class="url-bar">
                <div class="url-method">{{ api.method }}</div>
                <div class="url-text">{{ api.path }}</div>
                <a-space>
                  <a-button size="small" @click="copyApiMarkdown(api)">
                    <template #icon><IconCopy /></template>
                    复制 Markdown
                  </a-button>
                  <a-button type="primary" size="small" @click="copyPath(api.path)">
                    点击复制
                  </a-button>
                </a-space>
              </div>

              <div class="section-block">
                <h4 class="section-title">请求参数</h4>
                <div class="table-responsive">
                  <a-table
                    :data="api.params"
                    :pagination="false"
                    :bordered="false"
                    class="clean-table"
                  >
                    <template #columns>
                      <a-table-column title="参数名称" data-index="name" :width="150">
                        <template #cell="{ record }">
                          <span class="param-name">{{ record.name }}</span>
                        </template>
                      </a-table-column>
                      <a-table-column title="参数解释" data-index="desc" />
                      <a-table-column
                        title="是否必传"
                        data-index="required"
                        :width="100"
                        align="center"
                      >
                        <template #cell="{ record }">
                          <span :class="record.required ? 'text-required' : 'text-optional'">
                            {{ record.required ? '必传' : '非必传' }}
                          </span>
                        </template>
                      </a-table-column>
                      <a-table-column title="示例值" data-index="example" :width="200">
                        <template #cell="{ record }">
                          <span class="param-example">{{ record.example }}</span>
                        </template>
                      </a-table-column>
                    </template>
                  </a-table>
                </div>
              </div>

              <div class="section-block">
                <h4 class="section-title">返回结果</h4>

                <a-alert
                  v-if="api.alertText"
                  :type="(api.alertType as any)"
                  class="info-alert"
                >
                  <div style="white-space: pre-wrap">{{ api.alertText }}</div>
                </a-alert>

                <pre v-if="api.id === 'queryLocalLogStream'" class="stream-logs">{{ api.response }}</pre>
                <GiCodeView v-else class="response-block" type="json" :code-json="api.response" />
              </div>

              <div v-if="apiFixedCategoryNames[api.id] || apiCategoryFlagMap[api.id]" class="section-block">
                <h4 class="section-title">支持该功能的分类</h4>
                <a-alert type="normal" class="info-alert">
                  <div v-if="apiFixedCategoryNames[api.id]">本接口仅支持龙龙商品。</div>
                  <div v-else>以下分类已开启该功能，下单/操作时可对这些分类的商品调用本接口（数据取自当前平台已上架分类，实时同步）。</div>
                </a-alert>
                <a-spin v-if="!apiFixedCategoryNames[api.id] && !categoriesLoaded" :size="16" style="margin-top: 8px" />
                <template v-else>
                  <a-space v-if="supportedCategoryNames(api.id).length" wrap style="margin-top: 8px">
                    <a-tag v-for="name in supportedCategoryNames(api.id)" :key="name" color="arcoblue">
                      {{ name }}
                    </a-tag>
                  </a-space>
                  <div v-else class="supported-cats-empty">暂无已上架分类开启该功能</div>
                </template>
              </div>

              <div class="section-block">
                <div class="try-header">
                  <h4 class="section-title">在线调试</h4>
                  <a-space>
                    <a-button size="small" @click="fillExample(api)">填充示例数据</a-button>
                    <template v-if="isSSEApi(api.id)">
                      <a-button
                        v-if="!tryStates[api.id].streaming"
                        type="primary"
                        size="small"
                        @click="startStream(api)"
                      >
                        开始监听
                      </a-button>
                      <a-button v-else status="danger" size="small" @click="stopStream(api.id)">
                        停止监听
                      </a-button>
                    </template>
                    <a-button
                      v-else
                      type="primary"
                      size="small"
                      :loading="tryStates[api.id].sending"
                      @click="sendRequest(api)"
                    >
                      发送请求
                    </a-button>
                  </a-space>
                </div>

                <div class="try-params">
                  <div v-for="p in api.params" :key="p.name" class="try-param-row">
                    <span class="try-param-name">
                      {{ p.name }}
                      <span v-if="p.required" class="text-required">*</span>
                    </span>
                    <a-input
                      v-model="tryStates[api.id].values[p.name]"
                      :placeholder="p.name === 'uid' || p.name === 'key' ? '留空使用顶部调试凭据' : `示例：${p.example}`"
                      allow-clear
                    />
                  </div>
                </div>

                <template v-if="isSSEApi(api.id)">
                  <div v-if="tryStates[api.id].streamLogs" class="try-result">
                    <div class="try-result-meta">
                      <span>SSE 日志流</span>
                      <span v-if="tryStates[api.id].streaming" class="stream-live">监听中…</span>
                    </div>
                    <pre class="stream-logs">{{ tryStates[api.id].streamLogs }}</pre>
                  </div>
                </template>
                <div v-else-if="tryStates[api.id].response" class="try-result">
                  <div class="try-result-meta">
                    <span>
                      状态：
                      <span :class="tryStates[api.id].status === '200' ? 'status-ok' : 'status-err'">
                        {{ tryStates[api.id].status }}
                      </span>
                    </span>
                    <span>耗时：{{ tryStates[api.id].duration }}ms</span>
                    <a-button type="text" size="mini" @click="copyText(tryStates[api.id].response)">
                      <template #icon><IconCopy /></template>
                      复制结果
                    </a-button>
                  </div>
                  <GiCodeView class="response-block" type="json" :code-json="tryStates[api.id].response" />
                </div>
              </div>
            </div>
          </a-collapse-item>

        </a-collapse>
      </div>
    </div>
  </GiPageLayout>
</template>

<style scoped>
/* ---- 极简版 Base URL 样式 ---- */
.simple-base-url {
  display: flex;
  align-items: center;
  padding: 0 4px;
  margin-bottom: 16px;
  font-size: 14px;
  color: var(--color-text-2);
}

.simple-base-url code {
  padding: 2px 6px;
  margin: 0 8px;
  font-family: Consolas, monospace;
  color: var(--color-text-1);
  background-color: var(--color-fill-2);
  border-radius: 4px;
}

.simple-base-url .copy-icon {
  font-size: 16px;
  color: var(--color-text-3);
  cursor: pointer;
  transition: color 0.2s;
}

.copy-all-md-btn {
  margin-left: auto;
}

.simple-base-url .copy-icon:hover {
  color: var(--color-primary-light-4);
}

/* ---- 调试凭据栏 ---- */
.debug-creds-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  padding: 0 4px;
  margin-bottom: 16px;
  font-size: 14px;
  color: var(--color-text-2);
}

.creds-label {
  flex-shrink: 0;
}

.creds-input {
  width: 220px;
}

.creds-tip {
  font-size: 12px;
  color: var(--color-text-3);
}

/* ---- 在线调试 ---- */
.try-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}

.try-header .section-title {
  margin: 0;
}

.try-params {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-bottom: 12px;
}

.try-param-row {
  display: flex;
  gap: 12px;
  align-items: center;
}

.try-param-name {
  flex-shrink: 0;
  width: 120px;
  font-family: Consolas, monospace;
  font-size: 13px;
  color: var(--color-text-1);
  text-align: right;
}

.try-result-meta {
  display: flex;
  gap: 16px;
  align-items: center;
  margin-bottom: 8px;
  font-size: 13px;
  color: var(--color-text-2);
}

.status-ok {
  font-weight: 600;
  color: #00b42a;
}

.status-err {
  font-weight: 600;
  color: #f53f3f;
}

.stream-live {
  color: #00b42a;
}

.stream-logs {
  max-height: 320px;
  padding: 12px;
  margin: 0;
  overflow: auto;
  font-family: Consolas, monospace;
  font-size: 13px;
  line-height: 1.6;
  color: var(--color-text-1);
  white-space: pre-wrap;
  word-break: break-all;
  background-color: var(--color-fill-2);
  border: 1px solid var(--color-border-2);
  border-radius: 4px;
}

/* ---- 手机端适配 ---- */
@media (max-width: 768px) {
  .api-doc-wrapper {
    padding: 12px 8px;
  }

  /* 对接地址：允许换行，长地址断行显示 */
  .simple-base-url {
    flex-wrap: wrap;
    row-gap: 4px;
  }

  .simple-base-url code {
    word-break: break-all;
  }

  /* 调试凭据：输入框占满整行 */
  .creds-input {
    width: 100%;
  }

  .api-collapse :deep(.arco-collapse-item-header) {
    padding: 12px;
  }

  .api-detail-content,
  .php-doc-body {
    padding: 12px;
  }

  /* 收起态头部路径太挤，隐藏（展开后 url-bar 里有完整路径） */
  .header-right {
    display: none;
  }

  /* 在线调试参数行改上下排列 */
  .try-param-row {
    flex-direction: column;
    gap: 4px;
    align-items: stretch;
  }

  .try-param-name {
    width: auto;
    text-align: left;
  }

}

/* ---- API 文档整体布局 ---- */
.api-doc-wrapper {
  box-sizing: border-box;
  max-width: 100%;
  padding: 24px 16px;
  margin: 0 auto;
}

.api-collapse {
  background: transparent;
}

.api-item-card {
  margin-bottom: 12px;
  overflow: hidden;
  background-color: var(--color-bg-2);
  border: 1px solid transparent;
  border-radius: 8px;
  box-shadow: 0 2px 5px rgb(0 0 0 / 2%);
  transition: box-shadow 0.2s;
}

.api-item-card:hover {
  box-shadow: 0 4px 10px rgb(0 0 0 / 5%);
}

.api-collapse :deep(.arco-collapse-item-header) {
  padding: 16px 24px;
  background-color: transparent;
  border-bottom: none;
}

.api-collapse :deep(.arco-collapse-item-active .arco-collapse-item-header) {
  border-bottom: 1px solid var(--color-border-1);
}

.api-collapse :deep(.arco-collapse-item-content) {
  padding: 0;
  background-color: transparent;
}

/* 滚动容器 */
.scroll-container {
  height: 100%;
  overflow: hidden auto;
  background-color: var(--color-fill-1);
}

.api-header-content {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
}

.header-left {
  display: flex;
  gap: 12px;
  align-items: center;
}

.method-tag {
  justify-content: center;
  width: 56px;
  font-family: Consolas, monospace;
  font-weight: 600;
}

.api-title {
  font-size: 16px;
  font-weight: 600;
  color: var(--color-text-1);
}

.header-right {
  margin-right: 16px;
}

.api-path {
  font-family: Consolas, monospace;
  font-size: 14px;
  color: var(--color-text-3);
}

.api-detail-content {
  box-sizing: border-box;
  padding: 24px;
}

.url-bar {
  display: flex;
  align-items: center;
  padding: 6px 6px 6px 12px;
  margin-bottom: 24px;
  word-break: break-all;
  background-color: var(--color-fill-2);
  border: 1px solid var(--color-border-2);
  border-radius: 4px;
}

.url-method {
  margin-right: 12px;
  font-weight: 600;
  color: var(--color-text-2);
}

.url-text {
  flex: 1;
  margin-right: 12px;
  font-family: Consolas, monospace;
  font-size: 14px;
  color: var(--color-text-1);
}

.section-block {
  width: 100%;
  margin-bottom: 24px;
}

.section-block:last-child {
  margin-bottom: 0;
}

.section-title {
  margin: 0 0 12px;
  font-size: 15px;
  font-weight: 600;
  color: var(--color-text-1);
}

.table-responsive {
  width: 100%;
  overflow-x: auto;
}

/* 防止窄屏下表格列被压缩成文字竖排，超出宽度时横向滚动 */
.table-responsive :deep(.arco-table-element) {
  min-width: 620px;
}

.clean-table :deep(.arco-table-th) {
  font-weight: 600;
  color: var(--color-text-1);
  background-color: transparent;
  border-bottom: 1px solid var(--color-border-2);
}

.clean-table :deep(.arco-table-td) {
  border-bottom: 1px solid var(--color-border-1);
}

.param-name {
  font-family: Consolas, monospace;
  color: var(--color-text-1);
}

.param-example {
  font-family: Consolas, monospace;
  color: var(--color-text-3);
}

.text-required {
  font-size: 13px;
  color: #f53f3f;
}

.text-optional {
  font-size: 13px;
  color: var(--color-text-3);
}

.info-alert {
  margin-bottom: 12px;
  line-height: 1.6;
  border-radius: 4px;
}

.supported-cats-empty {
  margin-top: 8px;
  font-size: 13px;
  color: var(--color-text-3);
}

.response-block {
  margin: 0;
  overflow: hidden;
  font-size: 14px;
  border: 1px solid var(--color-border-2);
  border-radius: 4px;
}

/* ---- 29系统对接代码特有样式 ---- */
.php-doc-body {
  box-sizing: border-box;
  padding: 24px;
}

.hints-alert {
  margin-bottom: 24px;
}

.djk-tag-row {
  display: inline-flex;
  gap: 6px;
  align-items: center;
  padding: 4px 8px;
  margin-top: 6px;
  cursor: pointer;
  background: var(--color-fill-2);
  border: 1px solid var(--color-border);
  border-radius: 4px;
  transition: background 0.2s;
}

.djk-tag-row:hover {
  background: var(--color-fill-3);
}

.djk-tag {
  padding: 0;
  font-size: 13px;
  color: #d01965;
  background: none;
  border-radius: 0;
}

.copy-icon {
  font-size: 13px;
  color: var(--color-text-3);
}

.php-codes-list {
  display: flex;
  flex-direction: column;
  gap: 16px;
  width: 100%;
}

.php-code-item {
  width: 100%;
  overflow: hidden;
  border: 1px solid var(--color-border);
  border-radius: 8px;
}

.php-code-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 12px;
  background: var(--color-fill-2);
  border-bottom: 1px solid var(--color-border);
}

.php-code-label {
  font-size: 13px;
  font-weight: 600;
  color: var(--color-text-2);
}

.php-code-block {
  min-height: 80px;
  margin: 0;
  overflow: hidden;
  font-size: 13px;
}

/* 代码编辑器保持单行代码布局，窄屏只滚动代码，不把字符挤成竖排。 */
:deep(.php-code-block .cm-editor),
:deep(.response-block .cm-editor) {
  width: 100%;
  max-width: 100%;
}

:deep(.php-code-block .cm-scroller),
:deep(.response-block .cm-scroller) {
  overflow: auto;
}

:deep(.php-code-block .cm-content),
:deep(.response-block .cm-content) {
  min-width: max-content;
  white-space: pre;
}

:deep(.php-code-block .cm-line),
:deep(.response-block .cm-line) {
  white-space: pre;
  word-break: normal;
  overflow-wrap: normal;
}

@media (max-width: 768px) {
  .api-detail-content,
  .php-doc-body { padding: 12px; }

  .url-bar {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: 8px;
    word-break: normal;
  }

  .url-method,
  .url-text { min-width: 0; margin: 0; }
  .url-text { overflow-wrap: anywhere; word-break: normal; }
  .url-bar :deep(.arco-space) {
    grid-column: 1 / -1;
    display: flex;
    width: 100%;
  }
  .url-bar :deep(.arco-space-item) { flex: 1; min-width: 0; }
  .url-bar :deep(.arco-btn) { width: 100%; min-width: 0; }
}
</style>
