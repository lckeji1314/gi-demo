export interface PasskeyCredentialDescriptor {
  id: string
  type: string
  transports?: string[]
}

export interface PasskeyAssertionOptions {
  publicKey: {
    challenge: string
    timeout?: number
    rpId?: string
    userVerification?: string
    allowCredentials?: PasskeyCredentialDescriptor[]
  }
  mediation?: string
}

export interface PasskeyCreationOptions {
  publicKey: {
    rp: { id?: string, name: string }
    user: { id: string, name: string, displayName: string }
    challenge: string
    pubKeyCredParams: Array<{ type: string, alg: number }>
    timeout?: number
    excludeCredentials?: PasskeyCredentialDescriptor[]
    authenticatorSelection?: {
      authenticatorAttachment?: string
      requireResidentKey?: boolean
      residentKey?: string
      userVerification?: string
    }
    attestation?: string
  }
  mediation?: string
}

export interface PasskeyAssertionResponse {
  id: string
  rawId: string
  type: string
  response: {
    clientDataJSON: string
    authenticatorData: string
    signature: string
    userHandle?: string
  }
  clientExtensionResults: Record<string, unknown>
  authenticatorAttachment?: string | null
}

export interface PasskeyRegistrationResponse {
  id: string
  rawId: string
  type: string
  response: {
    clientDataJSON: string
    attestationObject: string
    transports?: string[]
  }
  clientExtensionResults: Record<string, unknown>
  authenticatorAttachment?: string | null
}

interface NavigatorUserAgentData {
  brands?: Array<{ brand: string, version: string }>
  mobile?: boolean
  platform?: string
}

interface PasskeyNavigator extends Navigator {
  brave?: { isBrave?: () => Promise<boolean> }
  userAgentData?: NavigatorUserAgentData
}

const detectBrowserName = async (nav: PasskeyNavigator): Promise<string> => {
  const userAgent = nav.userAgent || ''
  const brands = nav.userAgentData?.brands?.map(item => item.brand.toLowerCase()) || []

  try {
    if (nav.brave?.isBrave) {
      const isBrave = await Promise.race([
        nav.brave.isBrave(),
        new Promise<boolean>(resolve => setTimeout(() => resolve(false), 300))
      ])
      if (isBrave) return 'Brave'
    }
  } catch {
    // Continue with UA detection when Brave's optional API is unavailable.
  }

  if (/MicroMessenger/i.test(userAgent)) return '微信'
  if (/SamsungBrowser/i.test(userAgent)) return '三星'
  if (/EdgiOS|EdgA|Edg\//i.test(userAgent) || brands.some(brand => brand.includes('microsoft edge'))) return 'Edge'
  if (/OPiOS|OPR\/|Opera/i.test(userAgent) || brands.some(brand => brand.includes('opera'))) return 'Opera'
  if (/HuaweiBrowser/i.test(userAgent)) return '华为'
  if (/Quark/i.test(userAgent)) return '夸克'
  if (/UCBrowser|UCWEB/i.test(userAgent)) return 'UC'
  if (/MQQBrowser/i.test(userAgent)) return 'QQ'
  if (/FxiOS|Firefox/i.test(userAgent)) return 'Firefox'
  if (/CriOS|Chrome/i.test(userAgent) || brands.some(brand => brand.includes('google chrome'))) return 'Chrome'
  if (/Safari/i.test(userAgent)) return 'Safari'
  return 'Chrome'
}

const detectDeviceName = (nav: PasskeyNavigator): string => {
  const userAgent = nav.userAgent || ''
  const platform = `${nav.userAgentData?.platform || ''} ${nav.platform || ''}`
  const isAppleTablet = /iPad/i.test(userAgent)
    || (/Macintosh|MacIntel/i.test(`${userAgent} ${platform}`) && (nav.maxTouchPoints || 0) > 1)

  if (isAppleTablet) return '苹果平板'
  if (/iPhone|iPod/i.test(userAgent)) return '苹果手机'
  if (/Android/i.test(userAgent) || /Android/i.test(platform)) {
    return nav.userAgentData?.mobile === false || !/Mobile/i.test(userAgent) ? '安卓平板' : '安卓手机'
  }
  if (/Windows/i.test(`${userAgent} ${platform}`)) return 'Windows电脑'
  if (/Macintosh|Mac OS|MacIntel|macOS/i.test(`${userAgent} ${platform}`)) return 'Mac电脑'
  if (/Linux/i.test(`${userAgent} ${platform}`)) return 'Linux电脑'
  return '设备'
}

/** 生成绑定来源的默认别名，例如“我的苹果手机（Safari浏览器）”。 */
export const getPasskeyDeviceName = async (): Promise<string> => {
  if (typeof navigator === 'undefined') return '我的设备（Chrome浏览器）'
  const nav = navigator as PasskeyNavigator
  const browserName = await detectBrowserName(nav)
  return `我的${detectDeviceName(nav)}（${browserName}浏览器）`
}

const decodeBase64Url = (value: string): Uint8Array => {
  const normalized = value.replace(/-/g, '+').replace(/_/g, '/')
  const padded = normalized.padEnd(Math.ceil(normalized.length / 4) * 4, '=')
  const binary = window.atob(padded)
  const bytes = new Uint8Array(binary.length)
  for (let index = 0; index < binary.length; index += 1) {
    bytes[index] = binary.charCodeAt(index)
  }
  return bytes
}

const encodeBase64Url = (value: ArrayBuffer | ArrayBufferView): string => {
  const bytes = value instanceof ArrayBuffer
    ? new Uint8Array(value)
    : new Uint8Array(value.buffer, value.byteOffset, value.byteLength)
  let binary = ''
  for (let index = 0; index < bytes.length; index += 1) {
    binary += String.fromCharCode(bytes[index])
  }
  return window.btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/g, '')
}

const toBuffer = (value: string | ArrayBuffer): ArrayBuffer => {
  if (typeof value !== 'string') return value
  return new Uint8Array(decodeBase64Url(value)).buffer
}

const withBrowserTimeout = async <T>(operation: (signal: AbortSignal) => Promise<T>): Promise<T> => {
  const controller = new AbortController()
  // Do not leave a browser prompt or a stalled platform authenticator hanging indefinitely.
  const timer = window.setTimeout(() => controller.abort(), 35_000)
  try {
    return await operation(controller.signal)
  } finally {
    window.clearTimeout(timer)
  }
}

export const isPasskeySupported = (): boolean => {
  const secureContext = typeof window !== 'undefined'
    && (window.isSecureContext || ['localhost', '127.0.0.1', '[::1]'].includes(window.location.hostname))
  return secureContext
    && typeof window.PublicKeyCredential !== 'undefined'
    && typeof navigator !== 'undefined'
    && typeof navigator.credentials?.get === 'function'
}

export const authenticateWithPasskey = async (
  options: PasskeyAssertionOptions
): Promise<PasskeyAssertionResponse> => {
  if (!isPasskeySupported()) throw new Error('当前浏览器不支持通行密钥')

  const publicKey: PublicKeyCredentialRequestOptions = {
    challenge: toBuffer(options.publicKey.challenge),
    timeout: Math.min(options.publicKey.timeout || 30_000, 30_000),
    rpId: options.publicKey.rpId,
    userVerification: options.publicKey.userVerification as UserVerificationRequirement | undefined,
    allowCredentials: options.publicKey.allowCredentials?.map(item => ({
      id: toBuffer(item.id),
      type: item.type as PublicKeyCredentialType,
      transports: item.transports as AuthenticatorTransport[] | undefined
    }))
  }

  const credential = await withBrowserTimeout(signal => navigator.credentials.get({
    publicKey,
    signal
  } as CredentialRequestOptions & { signal: AbortSignal }))
  if (!credential || !('response' in credential)) throw new Error('未获取到通行密钥')

  const publicKeyCredential = credential as PublicKeyCredential
  const response = publicKeyCredential.response as AuthenticatorAssertionResponse
  return {
    id: publicKeyCredential.id,
    rawId: encodeBase64Url(publicKeyCredential.rawId),
    type: publicKeyCredential.type,
    response: {
      clientDataJSON: encodeBase64Url(response.clientDataJSON),
      authenticatorData: encodeBase64Url(response.authenticatorData),
      signature: encodeBase64Url(response.signature),
      ...(response.userHandle ? { userHandle: encodeBase64Url(response.userHandle) } : {})
    },
    clientExtensionResults: publicKeyCredential.getClientExtensionResults() as Record<string, unknown>,
    authenticatorAttachment: publicKeyCredential.authenticatorAttachment
  }
}

export const registerPasskey = async (
  options: PasskeyCreationOptions
): Promise<PasskeyRegistrationResponse> => {
  if (!isPasskeySupported()) throw new Error('当前浏览器不支持通行密钥')

  const publicKey: PublicKeyCredentialCreationOptions = {
    rp: options.publicKey.rp,
    user: {
      id: toBuffer(options.publicKey.user.id),
      name: options.publicKey.user.name,
      displayName: options.publicKey.user.displayName
    },
    challenge: toBuffer(options.publicKey.challenge),
    pubKeyCredParams: options.publicKey.pubKeyCredParams.map(item => ({
      type: item.type as PublicKeyCredentialType,
      alg: item.alg
    })),
    timeout: Math.min(options.publicKey.timeout || 30_000, 30_000),
    excludeCredentials: options.publicKey.excludeCredentials?.map(item => ({
      id: toBuffer(item.id),
      type: item.type as PublicKeyCredentialType,
      transports: item.transports as AuthenticatorTransport[] | undefined
    })),
    authenticatorSelection: options.publicKey.authenticatorSelection as AuthenticatorSelectionCriteria | undefined,
    attestation: options.publicKey.attestation as AttestationConveyancePreference | undefined
  }

  const credential = await withBrowserTimeout(signal => navigator.credentials.create({
    publicKey,
    signal
  } as CredentialCreationOptions & { signal: AbortSignal }))
  if (!credential || !('response' in credential)) throw new Error('未创建通行密钥')

  const publicKeyCredential = credential as PublicKeyCredential
  const response = publicKeyCredential.response as AuthenticatorAttestationResponse
  const transports = typeof response.getTransports === 'function' ? response.getTransports() : undefined
  return {
    id: publicKeyCredential.id,
    rawId: encodeBase64Url(publicKeyCredential.rawId),
    type: publicKeyCredential.type,
    response: {
      clientDataJSON: encodeBase64Url(response.clientDataJSON),
      attestationObject: encodeBase64Url(response.attestationObject),
      ...(transports?.length ? { transports } : {})
    },
    clientExtensionResults: publicKeyCredential.getClientExtensionResults() as Record<string, unknown>,
    authenticatorAttachment: publicKeyCredential.authenticatorAttachment
  }
}
