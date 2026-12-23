package analyzer

import (
	"github.com/stubbedev/phpkit/types"
)

const (
	functionCurlGetinfo = "curl_getinfo"
	curlComponentArg    = 1

	curlinfoEffectiveUrl           = "CURLINFO_EFFECTIVE_URL"
	curlinfoFiletime               = "CURLINFO_FILETIME"
	curlinfoTotalTime              = "CURLINFO_TOTAL_TIME"
	curlinfoNamelookupTime         = "CURLINFO_NAMELOOKUP_TIME"
	curlinfoConnectTime            = "CURLINFO_CONNECT_TIME"
	curlinfoPretransferTime        = "CURLINFO_PRETRANSFER_TIME"
	curlinfoStarttransferTime      = "CURLINFO_STARTTRANSFER_TIME"
	curlinfoRedirectCount          = "CURLINFO_REDIRECT_COUNT"
	curlinfoRedirectTime           = "CURLINFO_REDIRECT_TIME"
	curlinfoRedirectUrl            = "CURLINFO_REDIRECT_URL"
	curlinfoPrimaryIp              = "CURLINFO_PRIMARY_IP"
	curlinfoPrimaryPort            = "CURLINFO_PRIMARY_PORT"
	curlinfoLocalIp                = "CURLINFO_LOCAL_IP"
	curlinfoLocalPort              = "CURLINFO_LOCAL_PORT"
	curlinfoSizeUpload             = "CURLINFO_SIZE_UPLOAD"
	curlinfoSizeDownload           = "CURLINFO_SIZE_DOWNLOAD"
	curlinfoSpeedDownload          = "CURLINFO_SPEED_DOWNLOAD"
	curlinfoSpeedUpload            = "CURLINFO_SPEED_UPLOAD"
	curlinfoHeaderSize             = "CURLINFO_HEADER_SIZE"
	curlinfoHeaderOut              = "CURLINFO_HEADER_OUT"
	curlinfoRequestSize            = "CURLINFO_REQUEST_SIZE"
	curlinfoSslVerifyresult        = "CURLINFO_SSL_VERIFYRESULT"
	curlinfoContentLengthDownload  = "CURLINFO_CONTENT_LENGTH_DOWNLOAD"
	curlinfoContentLengthUpload    = "CURLINFO_CONTENT_LENGTH_UPLOAD"
	curlinfoContentType            = "CURLINFO_CONTENT_TYPE"
	curlinfoPrivate                = "CURLINFO_PRIVATE"
	curlinfoResponseCode           = "CURLINFO_RESPONSE_CODE"
	curlinfoHttpCode               = "CURLINFO_HTTP_CODE"
	curlinfoHttpConnectcode        = "CURLINFO_HTTP_CONNECTCODE"
	curlinfoHttpauthAvail          = "CURLINFO_HTTPAUTH_AVAIL"
	curlinfoProxyauthAvail         = "CURLINFO_PROXYAUTH_AVAIL"
	curlinfoOsErrno                = "CURLINFO_OS_ERRNO"
	curlinfoNumConnects            = "CURLINFO_NUM_CONNECTS"
	curlinfoSslEngines             = "CURLINFO_SSL_ENGINES"
	curlinfoCookielist             = "CURLINFO_COOKIELIST"
	curlinfoFtpEntryPath           = "CURLINFO_FTP_ENTRY_PATH"
	curlinfoAppconnectTime         = "CURLINFO_APPCONNECT_TIME"
	curlinfoCertinfo               = "CURLINFO_CERTINFO"
	curlinfoConditionUnmet         = "CURLINFO_CONDITION_UNMET"
	curlinfoRtspClientCseq         = "CURLINFO_RTSP_CLIENT_CSEQ"
	curlinfoRtspCseqRecv           = "CURLINFO_RTSP_CSEQ_RECV"
	curlinfoRtspServerCseq         = "CURLINFO_RTSP_SERVER_CSEQ"
	curlinfoRtspSessionId          = "CURLINFO_RTSP_SESSION_ID"
	curlinfoHttpVersion            = "CURLINFO_HTTP_VERSION"
	curlinfoProtocol               = "CURLINFO_PROTOCOL"
	curlinfoProxySslVerifyresult   = "CURLINFO_PROXY_SSL_VERIFYRESULT"
	curlinfoScheme                 = "CURLINFO_SCHEME"
	curlinfoContentLengthDownloadT = "CURLINFO_CONTENT_LENGTH_DOWNLOAD_T"
	curlinfoContentLengthUploadT   = "CURLINFO_CONTENT_LENGTH_UPLOAD_T"
	curlinfoSizeDownloadT          = "CURLINFO_SIZE_DOWNLOAD_T"
	curlinfoSizeUploadT            = "CURLINFO_SIZE_UPLOAD_T"
	curlinfoSpeedDownloadT         = "CURLINFO_SPEED_DOWNLOAD_T"
	curlinfoSpeedUploadT           = "CURLINFO_SPEED_UPLOAD_T"
	curlinfoAppconnectTimeT        = "CURLINFO_APPCONNECT_TIME_T"
	curlinfoConnectTimeT           = "CURLINFO_CONNECT_TIME_T"
	curlinfoFiletimeT              = "CURLINFO_FILETIME_T"
	curlinfoNamelookupTimeT        = "CURLINFO_NAMELOOKUP_TIME_T"
	curlinfoPretransferTimeT       = "CURLINFO_PRETRANSFER_TIME_T"
	curlinfoRedirectTimeT          = "CURLINFO_REDIRECT_TIME_T"
	curlinfoStarttransferTimeT     = "CURLINFO_STARTTRANSFER_TIME_T"
	curlinfoTotalTimeT             = "CURLINFO_TOTAL_TIME_T"
	curlinfoEffectiveMethod        = "CURLINFO_EFFECTIVE_METHOD"
	curlinfoProxyError             = "CURLINFO_PROXY_ERROR"
	curlinfoReferer                = "CURLINFO_REFERER"
	curlinfoRetryAfter             = "CURLINFO_RETRY_AFTER"
	curlinfoCainfo                 = "CURLINFO_CAINFO"
	curlinfoCapath                 = "CURLINFO_CAPATH"
	curlinfoPosttransferTimeT      = "CURLINFO_POSTTRANSFER_TIME_T"
	curlinfoQueueTimeT             = "CURLINFO_QUEUE_TIME_T"
	curlinfoUsedProxy              = "CURLINFO_USED_PROXY"
	curlinfoHttpauthUsed           = "CURLINFO_HTTPAUTH_USED"
	curlinfoProxyauthUsed          = "CURLINFO_PROXYAUTH_USED"
	curlinfoConnId                 = "CURLINFO_CONN_ID"
	curlinfoSizeDelivered          = "CURLINFO_SIZE_DELIVERED"

	curlStatUrl                   = "url"
	curlStatContentType           = "content_type"
	curlStatHttpCode              = "http_code"
	curlStatHeaderSize            = "header_size"
	curlStatRequestSize           = "request_size"
	curlStatFiletime              = "filetime"
	curlStatSslVerifyResult       = "ssl_verify_result"
	curlStatRedirectCount         = "redirect_count"
	curlStatTotalTime             = "total_time"
	curlStatNamelookupTime        = "namelookup_time"
	curlStatConnectTime           = "connect_time"
	curlStatPretransferTime       = "pretransfer_time"
	curlStatSizeUpload            = "size_upload"
	curlStatSizeDownload          = "size_download"
	curlStatSizeDelivered         = "size_delivered"
	curlStatSpeedDownload         = "speed_download"
	curlStatSpeedUpload           = "speed_upload"
	curlStatDownloadContentLength = "download_content_length"
	curlStatUploadContentLength   = "upload_content_length"
	curlStatStarttransferTime     = "starttransfer_time"
	curlStatRedirectTime          = "redirect_time"
	curlStatRedirectUrl           = "redirect_url"
	curlStatPrimaryIp             = "primary_ip"
	curlStatCertinfo              = "certinfo"
	curlStatPrimaryPort           = "primary_port"
	curlStatLocalIp               = "local_ip"
	curlStatLocalPort             = "local_port"
	curlStatHttpVersion           = "http_version"
	curlStatProtocol              = "protocol"
	curlStatSslVerifyresult       = "ssl_verifyresult"
	curlStatScheme                = "scheme"
	curlStatAppconnectTimeUs      = "appconnect_time_us"
	curlStatQueueTimeUs           = "queue_time_us"
	curlStatConnectTimeUs         = "connect_time_us"
	curlStatNamelookupTimeUs      = "namelookup_time_us"
	curlStatPretransferTimeUs     = "pretransfer_time_us"
	curlStatRedirectTimeUs        = "redirect_time_us"
	curlStatStarttransferTimeUs   = "starttransfer_time_us"
	curlStatPosttransferTimeUs    = "posttransfer_time_us"
	curlStatTotalTimeUs           = "total_time_us"
	curlStatRequestHeader         = "request_header"
	curlStatEffectiveMethod       = "effective_method"
	curlStatCapath                = "capath"
	curlStatCainfo                = "cainfo"
	curlStatUsedProxy             = "used_proxy"
	curlStatHttpauthUsed          = "httpauth_used"
	curlStatProxyauthUsed         = "proxyauth_used"
	curlStatConnId                = "conn_id"
)

type curlField struct {
	name  string
	build func(*types.Arena) types.Type
}

var curlComponents = [...]curlField{
	{curlinfoEffectiveUrl, plainString},
	{curlinfoFiletime, (*types.Arena).Int},
	{curlinfoTotalTime, (*types.Arena).Float},
	{curlinfoNamelookupTime, (*types.Arena).Float},
	{curlinfoConnectTime, (*types.Arena).Float},
	{curlinfoPretransferTime, (*types.Arena).Float},
	{curlinfoStarttransferTime, (*types.Arena).Float},
	{curlinfoRedirectCount, (*types.Arena).Int},
	{curlinfoRedirectTime, (*types.Arena).Float},
	{curlinfoRedirectUrl, stringOrFalse},
	{curlinfoPrimaryIp, plainString},
	{curlinfoPrimaryPort, (*types.Arena).Int},
	{curlinfoLocalIp, plainString},
	{curlinfoLocalPort, (*types.Arena).Int},
	{curlinfoSizeUpload, (*types.Arena).Float},
	{curlinfoSizeDownload, (*types.Arena).Float},
	{curlinfoSpeedDownload, (*types.Arena).Float},
	{curlinfoSpeedUpload, (*types.Arena).Float},
	{curlinfoHeaderSize, (*types.Arena).Int},
	{curlinfoHeaderOut, stringOrFalse},
	{curlinfoRequestSize, (*types.Arena).Int},
	{curlinfoSslVerifyresult, (*types.Arena).Int},
	{curlinfoContentLengthDownload, (*types.Arena).Float},
	{curlinfoContentLengthUpload, (*types.Arena).Float},
	{curlinfoContentType, stringOrFalse},
	{curlinfoPrivate, anything},
	{curlinfoResponseCode, (*types.Arena).Int},
	{curlinfoHttpCode, (*types.Arena).Int},
	{curlinfoHttpConnectcode, (*types.Arena).Int},
	{curlinfoHttpauthAvail, (*types.Arena).Int},
	{curlinfoProxyauthAvail, (*types.Arena).Int},
	{curlinfoOsErrno, (*types.Arena).Int},
	{curlinfoNumConnects, (*types.Arena).Int},
	{curlinfoSslEngines, stringList},
	{curlinfoCookielist, stringList},
	{curlinfoFtpEntryPath, stringOrFalse},
	{curlinfoAppconnectTime, (*types.Arena).Float},
	{curlinfoCertinfo, certificates},
	{curlinfoConditionUnmet, (*types.Arena).Int},
	{curlinfoRtspClientCseq, (*types.Arena).Int},
	{curlinfoRtspCseqRecv, (*types.Arena).Int},
	{curlinfoRtspServerCseq, (*types.Arena).Int},
	{curlinfoRtspSessionId, stringOrFalse},
	{curlinfoHttpVersion, (*types.Arena).Int},
	{curlinfoProtocol, (*types.Arena).Int},
	{curlinfoProxySslVerifyresult, (*types.Arena).Int},
	{curlinfoScheme, plainString},
	{curlinfoContentLengthDownloadT, (*types.Arena).Int},
	{curlinfoContentLengthUploadT, (*types.Arena).Int},
	{curlinfoSizeDownloadT, (*types.Arena).Int},
	{curlinfoSizeUploadT, (*types.Arena).Int},
	{curlinfoSpeedDownloadT, (*types.Arena).Int},
	{curlinfoSpeedUploadT, (*types.Arena).Int},
	{curlinfoAppconnectTimeT, (*types.Arena).Int},
	{curlinfoConnectTimeT, (*types.Arena).Int},
	{curlinfoFiletimeT, (*types.Arena).Int},
	{curlinfoNamelookupTimeT, (*types.Arena).Int},
	{curlinfoPretransferTimeT, (*types.Arena).Int},
	{curlinfoRedirectTimeT, (*types.Arena).Int},
	{curlinfoStarttransferTimeT, (*types.Arena).Int},
	{curlinfoTotalTimeT, (*types.Arena).Int},
	{curlinfoEffectiveMethod, plainString},
	{curlinfoProxyError, (*types.Arena).Int},
	{curlinfoReferer, stringOrFalse},
	{curlinfoRetryAfter, (*types.Arena).Int},
	{curlinfoCainfo, stringOrFalse},
	{curlinfoCapath, stringOrFalse},
	{curlinfoPosttransferTimeT, intOrFalse},
	{curlinfoQueueTimeT, intOrFalse},
	{curlinfoUsedProxy, intOrFalse},
	{curlinfoHttpauthUsed, intOrFalse},
	{curlinfoProxyauthUsed, intOrFalse},
	{curlinfoConnId, intOrFalse},
	{curlinfoSizeDelivered, intOrFalse},
}

var curlStats = [...]curlField{
	{curlStatUrl, plainString},
	{curlStatContentType, stringOrNull},
	{curlStatHttpCode, (*types.Arena).Int},
	{curlStatHeaderSize, (*types.Arena).Int},
	{curlStatRequestSize, (*types.Arena).Int},
	{curlStatFiletime, (*types.Arena).Int},
	{curlStatSslVerifyResult, (*types.Arena).Int},
	{curlStatRedirectCount, (*types.Arena).Int},
	{curlStatTotalTime, (*types.Arena).Float},
	{curlStatNamelookupTime, (*types.Arena).Float},
	{curlStatConnectTime, (*types.Arena).Float},
	{curlStatPretransferTime, (*types.Arena).Float},
	{curlStatSizeUpload, (*types.Arena).Float},
	{curlStatSizeDownload, (*types.Arena).Float},
	{curlStatSizeDelivered, (*types.Arena).Int},
	{curlStatSpeedDownload, (*types.Arena).Float},
	{curlStatSpeedUpload, (*types.Arena).Float},
	{curlStatDownloadContentLength, (*types.Arena).Float},
	{curlStatUploadContentLength, (*types.Arena).Float},
	{curlStatStarttransferTime, (*types.Arena).Float},
	{curlStatRedirectTime, (*types.Arena).Float},
	{curlStatRedirectUrl, plainString},
	{curlStatPrimaryIp, plainString},
	{curlStatCertinfo, certificates},
	{curlStatPrimaryPort, (*types.Arena).Int},
	{curlStatLocalIp, plainString},
	{curlStatLocalPort, (*types.Arena).Int},
	{curlStatHttpVersion, (*types.Arena).Int},
	{curlStatProtocol, (*types.Arena).Int},
	{curlStatSslVerifyresult, (*types.Arena).Int},
	{curlStatScheme, plainString},
	{curlStatAppconnectTimeUs, (*types.Arena).Int},
	{curlStatQueueTimeUs, (*types.Arena).Int},
	{curlStatConnectTimeUs, (*types.Arena).Int},
	{curlStatNamelookupTimeUs, (*types.Arena).Int},
	{curlStatPretransferTimeUs, (*types.Arena).Int},
	{curlStatRedirectTimeUs, (*types.Arena).Int},
	{curlStatStarttransferTimeUs, (*types.Arena).Int},
	{curlStatPosttransferTimeUs, (*types.Arena).Int},
	{curlStatTotalTimeUs, (*types.Arena).Int},
	{curlStatRequestHeader, plainString},
	{curlStatEffectiveMethod, plainString},
	{curlStatCapath, plainString},
	{curlStatCainfo, plainString},
	{curlStatUsedProxy, (*types.Arena).Int},
	{curlStatHttpauthUsed, (*types.Arena).Int},
	{curlStatProxyauthUsed, (*types.Arena).Int},
	{curlStatConnId, (*types.Arena).Int},
}

func stringOrFalse(ar *types.Arena) types.Type { return ar.Union(ar.String(0), ar.False()) }

func stringOrNull(ar *types.Arena) types.Type { return ar.Union(ar.String(0), ar.Null()) }

func intOrFalse(ar *types.Arena) types.Type { return ar.Union(ar.Int(), ar.False()) }

func stringList(ar *types.Arena) types.Type { return ar.List(ar.String(0), types.MaybeEmpty) }

func certificates(ar *types.Arena) types.Type {
	return ar.List(ar.Array(ar.String(0), ar.String(0), types.MaybeEmpty), types.MaybeEmpty)
}

func anything(ar *types.Arena) types.Type { return ar.Mixed(types.MixedAny) }

func curlGetinfo(c Call) (types.Type, bool) {
	component, ok := c.intArg(curlComponentArg)
	if !ok {
		return allCurlStats(c.Arena), true
	}
	for _, field := range curlComponents {
		if value, ok := c.from.intConstant(field.name); ok && value == component {
			return field.build(c.Arena), true
		}
	}
	return c.Arena.False(), true
}

func allCurlStats(ar *types.Arena) types.Type {
	items := make([]types.Type, len(curlStats))
	for i, field := range curlStats {
		items[i] = ar.ShapeItem(ar.StringLit(field.name), field.build(ar), false)
	}
	return ar.Benevolent(ar.Shape(types.ShapeSpec{Items: items}), ar.False())
}
