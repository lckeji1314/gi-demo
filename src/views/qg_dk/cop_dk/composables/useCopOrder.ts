/** 打卡类型列表 */
export const markList = [
  { key: '0', value: '上班' },
  { key: '1', value: '因公外出' },
  { key: '2', value: '假期' },
  { key: '3', value: '请假' },
  { key: '4', value: '轮岗' },
  { key: '5', value: '回校' },
  { key: '6', value: '外宿' },
  { key: '7', value: '在家' },
  { key: '8', value: '下班' },
  { key: '9', value: '学习' },
  { key: '10', value: '毕业设计' },
  { key: '11', value: '院区轮转' },
  { key: '13', value: '集训' },
  { key: '14', value: '休息' }
]

/** 平台列表 */
export const platformList = [
  { value: 'zxjy', label: '职校家园' },
  { value: 'qzt', label: '黔职通' },
  { value: 'gxy', label: '工学云' },
  { value: 'xyb', label: '校友帮' },
  { value: 'xxy', label: '习讯云&宁夏' },
  { value: 'xxt', label: '学习通' },
  { value: 'hzj', label: '慧职教' },
  { value: 'gxzy', label: '广西职业' },
  { value: 'jxzhjy', label: '江西智慧教育' },
  { value: 'cxy', label: '成学云' },
  { value: 'bx', label: '博行' }
]

/** 默认表单数据 */
export const defaultOrderForm = {
  id: 0,
  platform: 'zxjy',
  runType: 1,
  school: '',
  schoolName: '',
  schoolId: '',
  url: '',
  addressName: '',
  up_remark: '0',
  down_remark: '8',
  phone: '',
  password: '',
  name: '',
  gwName: '',
  customizedGwName: '',
  phone_name: 'HUAWEI|HUAWEIELE AL00|11',
  country: '中国',
  province: '',
  city: '',
  area: '',
  adcode: '',
  addressOld: '',
  officialAddress: '',
  jobAddress: '',
  address: '',
  lat: '',
  lng: '',
  reason: '',
  projectName: '',
  desctext: '',
  randomLocation: true,
  check_time: '',
  up_check_time: '',
  down_check_time: '',
  check_week: [] as string[],
  end_time: '',
  projectStartTime: '',
  nowWeekNum: 0,
  wxpush: '',
  day_paper: false,
  week_paper: false,
  month_paper: false,
  weekPaperSubmitWeek: 7,
  monthPaperSubmitMonth: 0,
  paper_router: 2,
  payType: 0,
  holiday: false,
  paperNumSetting: {
    day: { minSize: 0, maxSize: 0 },
    week: { minSize: 0, maxSize: 0 },
    month: { minSize: 0, maxSize: 0 },
    summary: { minSize: 0, maxSize: 0 }
  }
}

/** 批量操作列表 */
export const batchList = [
  { value: 'batchOpenOrder', label: '批量启动订单' },
  { value: 'batchCloseOrder', label: '批量暂停订单' },
  { value: 'batchOpenHoliday', label: '批量绑定法定节假日' },
  { value: 'batchCloseHoliday', label: '批量解绑法定节假日' },
  { value: 'batchDelOrder', label: '批量删除订单' }
]
