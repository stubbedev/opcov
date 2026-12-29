<?php

namespace {

function addslashes($string): ?string {}

function base64_encode($string): string {}

function basename($path, $suffix): ?string {}

function bin2hex($string): string {}

function bindtextdomain(string $domain, string $directory) {}

function chdir(string $directory) {}

function checkdnsrr(string $hostname, $type) {}

function chgrp(string $filename, $group) {}

function chmod(string $filename, $permissions) {}

function chown(string $filename, $user) {}

function clearstatcache($clear_realpath_cache, string $filename) {}

function copy(string $from, string $to, $context) {}

function curl_file_create(string $filename, $mime_type, $posted_filename) {}

function curl_init(string $url) {}

function date_create_from_format($format, string $datetime, $timezone) {}

function date_create_immutable_from_format($format, string $datetime, $timezone) {}

function date_default_timezone_get(): string {}

function date_parse_from_format($format, string $datetime) {}

function dba_open(string $path, $mode, $handler, $permission, $map_size, $flags) {}

function dba_popen(string $path, $mode, $handler, $permission, $map_size, $flags) {}

function decbin($num): string {}

function dechex($num): string {}

function decoct($num): string {}

function dir(string $directory, $context) {}

function dirname($path, $levels): ?string {}

function disk_free_space(string $directory) {}

function disk_total_space(string $directory) {}

function diskfreespace(string $directory) {}

function dns_check_record(string $hostname, $type) {}

function dns_get_mx(string $hostname, $hosts, $weights) {}

function dns_get_record(string $hostname, $type, $authoritative_name_servers, $additional_records, $raw) {}

function enchant_broker_dict_exists($broker, string $tag) {}

function enchant_broker_request_dict($broker, string $tag) {}

function enchant_broker_request_pwl_dict($broker, string $filename) {}

function enchant_broker_set_dict_path($broker, $type, string $path) {}

function enchant_broker_set_ordering($broker, string $tag, string $ordering) {}

function enchant_dict_add($dictionary, string $word) {}

function enchant_dict_add_to_personal($dictionary, string $word) {}

function enchant_dict_add_to_session($dictionary, string $word) {}

function enchant_dict_check($dictionary, string $word) {}

function enchant_dict_is_added($dictionary, string $word) {}

function enchant_dict_is_in_session($dictionary, string $word) {}

function enchant_dict_quick_check($dictionary, string $word, $suggestions) {}

function enchant_dict_remove($dictionary, string $word) {}

function enchant_dict_remove_from_session($dictionary, string $word) {}

function enchant_dict_store_replacement($dictionary, string $misspelled, string $correct) {}

function enchant_dict_suggest($dictionary, string $word) {}

function error_log($message, $message_type, string $destination, $additional_headers) {}

function escapeshellarg(string $arg): string {}

function escapeshellcmd(string $command): string {}

function exec(string $command, $output, $result_code) {}

function exif_imagetype(string $filename) {}

function exif_read_data(string $file, $required_sections, $as_arrays, $read_thumbnail) {}

function exif_thumbnail(string $file, $width, $height, $image_type) {}

function file(string $filename, $flags, $context) {}

function file_exists($filename): bool {}

function file_get_contents(string $filename, $use_include_path, $context, $offset, $length) {}

function file_put_contents(string $filename, $data, $flags, $context) {}

function finfo_file($finfo, string $filename, $flags, $context) {}

function finfo_open($flags, string $magic_database) {}

function fnmatch(string $pattern, string $filename, $flags) {}

function fopen(string $filename, $mode, $use_include_path, $context) {}

function ftok(string $filename, $project_id) {}

function get_debug_type($value): string {}

function get_headers(string $url, $associative, $context) {}

function get_meta_tags(string $filename, $use_include_path) {}

function getcwd(): string {}

function getenv($name, $local_only): string {}

function gethostbyaddr(string $ip) {}

function gethostbyname(string $hostname) {}

function gethostbynamel(string $hostname) {}

function gethostname(): string {}

function getimagesize(string $filename, $image_info) {}

function getmxrr(string $hostname, $hosts, $weights) {}

function getprotobyname(string $protocol) {}

function getservbyname(string $service, string $protocol) {}

function getservbyport($port, string $protocol) {}

function gettype($value): string {}

function glob(string $pattern, $flags) {}

function grapheme_levenshtein($string1, $string2, $insertion_cost, $replacement_cost, $deletion_cost, string $locale) {}

function grapheme_stripos($haystack, $needle, $offset, string $locale) {}

function grapheme_stristr($haystack, $needle, $beforeNeedle, string $locale) {}

function grapheme_strpos($haystack, $needle, $offset, string $locale) {}

function grapheme_strripos($haystack, $needle, $offset, string $locale) {}

function grapheme_strrpos($haystack, $needle, $offset, string $locale) {}

function grapheme_strstr($haystack, $needle, $beforeNeedle, string $locale) {}

function grapheme_substr($string, $offset, $length, string $locale) {}

function gzfile(string $filename, $use_include_path) {}

function gzopen(string $filename, $mode, $use_include_path) {}

function highlight_file(string $filename, $return) {}

function imagecreatefromavif(string $filename) {}

function imagecreatefrombmp(string $filename) {}

function imagecreatefromgd(string $filename) {}

function imagecreatefromgd2(string $filename) {}

function imagecreatefromgd2part(string $filename, $x, $y, $width, $height) {}

function imagecreatefromgif(string $filename) {}

function imagecreatefromjpeg(string $filename) {}

function imagecreatefrompng(string $filename) {}

function imagecreatefromtga(string $filename) {}

function imagecreatefromwbmp(string $filename) {}

function imagecreatefromwebp(string $filename) {}

function imagecreatefromxbm(string $filename) {}

function imagecreatefromxpm(string $filename) {}

function imageloadfont(string $filename) {}

function imap_mail(string $to, string $subject, string $message, string $additional_headers, string $cc, string $bcc, string $return_path) {}

function imap_open(string $mailbox, $user, $password, $flags, $retries, $options) {}

function inet_ntop($ip): string {}

function inet_pton(string $ip) {}

function ip2long(string $ip) {}

function iptcembed($iptc_data, string $filename, $spool) {}

function is_dir($filename): bool {}

function is_executable($filename): bool {}

function is_file($filename): bool {}

function is_link($filename): bool {}

function is_readable($filename): bool {}

function is_uploaded_file(string $filename) {}

function is_writable($filename): bool {}

function is_writeable($filename): bool {}

function lcfirst($string): ?string {}

function lchgrp(string $filename, $group) {}

function lchown(string $filename, $user) {}

function ldap_dn2ufn(string $dn) {}

function ldap_explode_dn(string $dn, $with_attrib) {}

function link(string $target, string $link) {}

function linkinfo(string $path) {}

function locale_add_likely_subtags(string $locale) {}

function locale_canonicalize(string $locale) {}

function locale_filter_matches(string $languageTag, string $locale, $canonicalize) {}

function locale_get_all_variants(string $locale) {}

function locale_get_display_language(string $locale, string $displayLocale) {}

function locale_get_display_name(string $locale, string $displayLocale) {}

function locale_get_display_region(string $locale, string $displayLocale) {}

function locale_get_display_script(string $locale, string $displayLocale) {}

function locale_get_display_variant(string $locale, string $displayLocale) {}

function locale_get_keywords(string $locale) {}

function locale_get_primary_language(string $locale) {}

function locale_get_region(string $locale) {}

function locale_get_script(string $locale) {}

function locale_is_right_to_left(string $locale) {}

function locale_lookup($languageTag, string $locale, $canonicalize, string $defaultLocale) {}

function locale_minimize_subtags(string $locale) {}

function locale_parse(string $locale) {}

function locale_set_default(string $locale) {}

function ltrim($string, $characters): ?string {}

function mail(string $to, string $subject, string $message, string $additional_headers, string $additional_params) {}

function mb_http_output(string $encoding) {}

function mb_send_mail(string $to, string $subject, string $message, string $additional_headers, string $additional_params) {}

function md5_file(string $filename, $binary) {}

/** @throws \TypeError */
function mime_content_type(string $filename) {}

function mkdir(string $directory, $permissions, $recursive, $context) {}

function move_uploaded_file(string $from, string $to) {}

function oci_lob_export($lob, string $filename, $offset, $length) {}

function oci_lob_import($lob, string $filename) {}

function ocisavelobfile($lob, string $filename) {}

function ociwritelobtofile($lob, string $filename, $offset, $length) {}

function opendir(string $directory, $context) {}

function openssl_cms_decrypt(string $input_filename, string $output_filename, $certificate, $private_key, $encoding) {}

function openssl_cms_encrypt(string $input_filename, string $output_filename, $certificate, $headers, $flags, $encoding, $cipher_algo) {}

function openssl_cms_sign(string $input_filename, string $output_filename, $certificate, $private_key, $headers, $flags, $encoding, string $untrusted_certificates_filename) {}

function openssl_cms_verify($input_filename, $flags, string $certificates, $ca_info, string $untrusted_certificates_filename, string $content, string $pk7, string $sigfile, $encoding) {}

function openssl_csr_export_to_file($csr, string $output_filename, $no_text) {}

function openssl_pkcs12_export_to_file($certificate, string $output_filename, $private_key, $passphrase, $options) {}

function openssl_pkcs7_decrypt(string $input_filename, string $output_filename, $certificate, $private_key) {}

function openssl_pkcs7_encrypt(string $input_filename, string $output_filename, $certificate, $headers, $flags, $cipher_algo) {}

function openssl_pkcs7_sign(string $input_filename, string $output_filename, $certificate, $private_key, $headers, $flags, string $untrusted_certificates_filename) {}

function openssl_pkcs7_verify(string $input_filename, $flags, string $signers_certificates_filename, $ca_info, string $untrusted_certificates_filename, string $content, string $output_filename) {}

function openssl_pkey_export_to_file($key, string $output_filename, $passphrase, $options) {}

function openssl_private_decrypt($data, $decrypted_data, $private_key, $padding, string $digest_algo) {}

function openssl_public_encrypt($data, $encrypted_data, $public_key, $padding, string $digest_algo) {}

function openssl_x509_checkpurpose($certificate, $purpose, $ca_info, string $untrusted_certificates_file) {}

function openssl_x509_export_to_file($certificate, string $output_filename, $no_text) {}

function parse_ini_file(string $filename, $process_sections, $scanner_mode) {}

function passthru(string $command, $result_code) {}

function pcntl_exec(string $path, $args, $env_vars) {}

function pg_connect(string $connection_string, $flags) {}

function pg_pconnect(string $connection_string, $flags) {}

function pg_trace(string $filename, $mode, $connection, $trace_mode) {}

function php_ini_loaded_file(): string {}

function php_ini_scanned_files(): string {}

function php_sapi_name(): string {}

function php_strip_whitespace(string $filename) {}

function php_uname($mode): string {}

function phpversion($extension): string {}

function popen(string $command, $mode) {}

function posix_access(string $filename, $flags) {}

function posix_eaccess(string $filename, $flags) {}

function posix_mkfifo(string $filename, $permissions) {}

function posix_mknod(string $filename, $flags, $major, $minor) {}

function posix_pathconf(string $path, $name) {}

function preg_quote($str, $delimiter): ?string {}

function pspell_new_personal(string $filename, $language, $spelling, $jargon, $encoding, $mode) {}

function rawurlencode($string): string {}

function readfile(string $filename, $use_include_path, $context) {}

function readgzfile(string $filename, $use_include_path) {}

function readline_read_history(string $filename) {}

function readline_write_history(string $filename) {}

function readlink(string $path): string {}

function realpath(string $path): string {}

function rename(string $from, string $to, $context) {}

function rmdir(string $directory, $context) {}

function rtrim($string, $characters): ?string {}

function scandir(string $directory, $sorting_order, $context) {}

function session_create_id(string $prefix) {}

function session_name(string $name) {}

function session_save_path(string $path) {}

function set_include_path(string $include_path) {}

function sha1_file(string $filename, $binary) {}

function shell_exec(string $command) {}

function show_source(string $filename, $return) {}

function simplexml_load_file(string $filename, $class_name, $options, $namespace_or_prefix, $is_prefix) {}

function snmp_read_mib(string $filename) {}

function socket_addrinfo_lookup(string $host, string $service, $hints) {}

function spl_object_hash($object): string {}

function str_pad($string, $length, $pad_string, $pad_type): ?string {}

function str_repeat($string, $times): ?string {}

function str_replace($search, $replace, $subject, $count): ?string {}

function stream_resolve_include_path(string $filename) {}

function strrchr($haystack, $needle, $before_needle): ?string {}

function strrev($string): ?string {}

function strstr($haystack, $needle, $before_needle): ?string {}

function strtolower($string): ?string {}

function strtoupper($string): ?string {}

function strtr($string, $from, $to): ?string {}

function substr($string, $offset, $length): ?string {}

function swoole_name_resolver_lookup(string $name, $ctx) {}

function symlink(string $target, string $link) {}

function sys_get_temp_dir(): string {}

function system(string $command, $result_code) {}

function tempnam(string $directory, string $prefix): string {}

function tidy_parse_file(string $filename, $config, $encoding, $useIncludePath) {}

function tidy_repair_file(string $filename, $config, $encoding, $useIncludePath) {}

function timezone_open(string $timezone) {}

function touch(string $filename, $mtime, $atime) {}

function trim($string, $characters): ?string {}

function ucfirst($string): ?string {}

function ucwords($string, $separators): ?string {}

function uniqid($prefix, $more_entropy): ?string {}

function unlink(string $filename, $context) {}

function urlencode($string): string {}

function xmlwriter_open_uri(string $uri) {}

function xmlwriter_start_document($writer, $version, string $encoding, $standalone) {}

function zip_open(string $filename) {}

class CURLFile
{
    public function __construct(string $filename, $mime_type, $posted_filename) {}
}

class DOMDocument
{
    public function createAttribute(string $localName) {}

    public function getElementsByTagName(string $qualifiedName) {}

    public function getElementsByTagNameNS(string $namespace, string $localName) {}

    public function load(string $filename, $options) {}

    public function loadHTMLFile(string $filename, $options) {}

    public function relaxNGValidate(string $filename) {}

    public function save(string $filename, $options) {}

    public function saveHTMLFile(string $filename) {}

    public function schemaValidate(string $filename, $flags) {}
}

class DOMElement
{
    public function getElementsByTagName(string $qualifiedName) {}

    public function getElementsByTagNameNS(string $namespace, string $localName) {}
}

class DOMNode
{
    public function C14NFile(string $uri, $exclusive, $withComments, $xpath, $nsPrefixes) {}
}

class DOMXPath
{
    public function quote(string $str) {}

    public function registerPhpFunctionNS(string $namespaceURI, string $name, $callable) {}
}

class DateTime
{
    public function createFromFormat($format, string $datetime, $timezone) {}
}

class DateTimeImmutable
{
    public function createFromFormat($format, string $datetime, $timezone) {}
}

class DateTimeZone
{
    public function __construct(string $timezone) {}
}

class DirectoryIterator
{
    public function __construct(string $directory) {}
}

class EvLoop
{
    public function stat(string $path, $interval, $callback, $data, $priority) {}
}

class EvStat
{
    public function __construct(string $path, $interval, $callback, $data, $priority) {}

    public function createStopped(string $path, $interval, $callback, $data, $priority) {}

    public function set(string $path, $interval) {}
}

class FilesystemIterator
{
    public function __construct(string $directory, $flags) {}
}

class GlobIterator
{
    public function __construct(string $pattern, $flags) {}
}

class Locale
{
    public function addLikelySubtags(string $locale) {}

    public function canonicalize(string $locale) {}

    public function filterMatches(string $languageTag, string $locale, $canonicalize) {}

    public function getAllVariants(string $locale) {}

    public function getDisplayLanguage(string $locale, string $displayLocale) {}

    public function getDisplayName(string $locale, string $displayLocale) {}

    public function getDisplayRegion(string $locale, string $displayLocale) {}

    public function getDisplayScript(string $locale, string $displayLocale) {}

    public function getDisplayVariant(string $locale, string $displayLocale) {}

    public function getKeywords(string $locale) {}

    public function getPrimaryLanguage(string $locale) {}

    public function getRegion(string $locale) {}

    public function getScript(string $locale) {}

    public function isRightToLeft(string $locale) {}

    public function lookup($languageTag, string $locale, $canonicalize, string $defaultLocale) {}

    public function minimizeSubtags(string $locale) {}

    public function parseLocale(string $locale) {}

    public function setDefault(string $locale) {}
}

class OCILob
{
    public function export(string $filename, $offset, $length) {}

    public function import(string $filename) {}

    public function saveFile(string $filename) {}

    public function writeToFile(string $filename, $offset, $length) {}
}

class Phar
{
    public function __construct(string $filename, $flags, $alias) {}

    public function addEmptyDir(string $directory) {}

    public function addFile(string $filename, $localName) {}

    public function addFromString(string $localName, $contents) {}

    public function buildFromDirectory(string $directory, $pattern) {}

    public function copy(string $from, string $to) {}

    public function createDefaultStub(string $index, string $webIndex) {}

    public function delete(string $localName) {}

    public function extractTo(string $directory, $files, $overwrite) {}

    public function isValidPharFilename(string $filename, $executable) {}

    public function loadPhar(string $filename, $alias) {}

    public function mount(string $pharPath, string $externalPath) {}

    public function offsetExists(string $localName) {}

    public function offsetGet(string $localName) {}

    public function offsetSet(string $localName, $value) {}

    public function offsetUnset(string $localName) {}

    public function unlinkArchive(string $filename) {}
}

class PharData
{
    public function __construct(string $filename, $flags, $alias, $format) {}

    public function addEmptyDir(string $directory) {}

    public function addFile(string $filename, $localName) {}

    public function addFromString(string $localName, $contents) {}

    public function buildFromDirectory(string $directory, $pattern) {}

    public function copy(string $from, string $to) {}

    public function createDefaultStub(string $index, string $webIndex) {}

    public function delete(string $localName) {}

    public function extractTo(string $directory, $files, $overwrite) {}

    public function isValidPharFilename(string $filename, $executable) {}

    public function loadPhar(string $filename, $alias) {}

    public function mount(string $pharPath, string $externalPath) {}

    public function offsetExists(string $localName) {}

    public function offsetGet(string $localName) {}

    public function offsetSet(string $localName, $value) {}

    public function offsetUnset(string $localName) {}

    public function unlinkArchive(string $filename) {}
}

class PharFileInfo
{
    public function __construct(string $filename) {}
}

class RecursiveDirectoryIterator
{
    public function __construct(string $directory, $flags) {}
}

class SNMP
{
    public function __construct($version, string $hostname, string $community, $timeout, $retries) {}
}

class SQLite3
{
    public function __construct(string $filename, $flags, $encryptionKey) {}

    public function backup($destination, string $sourceDatabase, string $destinationDatabase) {}

    public function open(string $filename, $flags, $encryptionKey) {}

    public function openBlob($table, $column, $rowid, string $database, $flags) {}
}

class SimpleXMLElement
{
    public function asXML(string $filename) {}

    public function saveXML(string $filename) {}
}

class SoapFault
{
    public function __construct($code, $string, $actor, $details, $name, $headerFault, string $lang) {}
}

class SplFileInfo
{
    public function __construct(string $filename) {}
}

class SplFileObject
{
    public function __construct(string $filename, $mode, $useIncludePath, $context) {}
}

class XMLReader
{
    public function XML($source, string $encoding, $flags) {}

    public function fromStream($stream, string $encoding, $flags, string $documentUri) {}

    public function fromString($source, string $encoding, $flags) {}

    public function fromUri(string $uri, string $encoding, $flags) {}

    public function open(string $uri, string $encoding, $flags) {}

    public function setRelaxNGSchema(string $filename) {}

    public function setRelaxNGSchemaSource(string $source) {}

    public function setSchema(string $filename) {}
}

class XMLWriter
{
    public function openUri(string $uri) {}

    public function startDocument($version, string $encoding, $standalone) {}

    public function toUri(string $uri) {}
}

class XSLTProcessor
{
    public function getParameter(string $namespace, string $name) {}

    public function registerPHPFunctionNS(string $namespaceURI, string $name, $callable) {}

    public function removeParameter(string $namespace, string $name) {}

    public function setParameter(string $namespace, $name, string $value) {}

    public function setProfiling(string $filename) {}

    public function transformToUri($document, string $uri) {}
}

class ZipArchive
{
    public function addFile(string $filepath, $entryname, $start, $length, $flags) {}

    public function addGlob(string $pattern, $flags, $options) {}

    public function addPattern(string $pattern, $path, $options) {}

    public function extractTo(string $pathto, $files) {}

    public function getFromName(string $name, $len, $flags) {}

    public function getStream(string $name) {}

    public function getStreamName(string $name, $flags) {}

    public function locateName(string $name, $flags) {}

    public function open(string $filename, $flags) {}

    public function replaceFile(string $filepath, $index, $start, $length, $flags) {}

    public function statName(string $name, $flags) {}
}

class finfo
{
    public function __construct($flags, string $magic_database) {}

    public function file(string $filename, $flags, $context) {}
}

class tidy
{
    public function __construct(string $filename, $config, $encoding, $useIncludePath) {}

    public function parseFile(string $filename, $config, $encoding, $useIncludePath) {}

    public function repairFile(string $filename, $config, $encoding, $useIncludePath) {}
}
}

namespace Dom {

class Document
{
    public function createAttribute(string $localName) {}

    public function getElementsByClassName(string $classNames) {}

    public function getElementsByTagName(string $qualifiedName) {}

    public function getElementsByTagNameNS(string $namespace, string $localName) {}

    public function relaxNgValidate(string $filename) {}

    public function schemaValidate(string $filename, $flags) {}
}

class Element
{
    public function getElementsByClassName(string $classNames) {}

    public function getElementsByTagName(string $qualifiedName) {}

    public function getElementsByTagNameNS(string $namespace, string $localName) {}
}

class HTMLDocument
{
    public function createEmpty(string $encoding) {}

    public function createFromFile(string $path, $options, string $overrideEncoding) {}

    public function createFromString($source, $options, string $overrideEncoding) {}

    public function saveHtmlFile(string $filename) {}

    public function saveXmlFile(string $filename, $options) {}
}

class Implementation
{
    public function createDocument(string $namespace, string $qualifiedName, $doctype) {}

    public function createDocumentType(string $qualifiedName, string $publicId, string $systemId) {}

    public function createHTMLDocument(string $title) {}
}

class Node
{
    public function C14NFile(string $uri, $exclusive, $withComments, $xpath, $nsPrefixes) {}
}

class XMLDocument
{
    public function createEmpty($version, string $encoding) {}

    public function createFromFile(string $path, $options, string $overrideEncoding) {}

    public function createFromString($source, $options, string $overrideEncoding) {}

    public function saveXmlFile(string $filename, $options) {}
}

class XPath
{
    public function quote(string $str) {}
}
}

namespace MongoDB\BSON {

class Document
{
    public static function fromPHP(array $value) {}
}

class Javascript
{
    /** @throws \MongoDB\Driver\Exception\InvalidArgumentException */
    public function __construct(string $code, array $scope) {}
}

class PackedArray
{
    public static function fromPHP(array $value) {}
}

class Regex
{
    /** @throws \MongoDB\Driver\Exception\InvalidArgumentException */
    public function __construct(string $pattern, string $flags) {}
}
}

namespace MongoDB\Driver {

class BulkWrite
{
    /** @param array{comment?: array, let?: array} $options */
    public function __construct($options) {}

    /** @param array{collation?: array, hint?: array} $deleteOptions */
    public function delete(array $filter, $deleteOptions) {}

    public function insert(array $document) {}

    /** @param array{arrayFilters?: array, collation?: array, hint?: array, sort?: array} $updateOptions */
    public function update(array $filter, array $newObj, $updateOptions) {}
}

class BulkWriteCommand
{
    /** @param array{comment?: array, let?: array} $options */
    public function __construct($options) {}

    /** @param array{collation?: array, hint?: array} $options */
    public function deleteMany($namespace, array $filter, $options) {}

    /** @param array{collation?: array, hint?: array} $options */
    public function deleteOne($namespace, array $filter, $options) {}

    public function insertOne($namespace, array $document) {}

    /** @param array{collation?: array, hint?: array, sort?: array} $options */
    public function replaceOne($namespace, array $filter, array $replacement, $options) {}

    /** @param array{arrayFilters?: array, collation?: array, hint?: array} $options */
    public function updateMany($namespace, array $filter, array $update, $options) {}

    /** @param array{arrayFilters?: array, collation?: array, hint?: array, sort?: array} $options */
    public function updateOne($namespace, array $filter, array $update, $options) {}
}

class ClientEncryption
{
    /** @param array{kmsProviders?: array, tlsOptions?: array} $options */
    public function __construct($options) {}

    /** @param array{masterKey?: array} $options */
    public function createDataKey($kmsProvider, $options) {}

    /** @param array{rangeOpts?: array{max?: array, min?: array}} $options */
    public function encrypt(array $value, $options) {}

    /** @param array{rangeOpts?: array{max?: array, min?: array}} $options */
    public function encryptExpression(array $expr, $options) {}

    /** @param array{masterKey?: array} $options */
    public function rewrapManyDataKey(array $filter, $options) {}
}

class Command
{
    public function __construct(array $document, $commandOptions) {}
}

class Manager
{
    /** @param array{autoEncryption?: array{encryptedFieldsMap?: array, extraOptions?: array, kmsProviders?: array, schemaMap?: array, tlsOptions?: array}} $driverOptions */
    public function __construct($uri, array $uriOptions, $driverOptions) {}

    /** @param array{kmsProviders?: array, tlsOptions?: array} $options */
    public function createClientEncryption($options) {}
}

class Query
{
    /** @param array{collation?: array, comment?: array, hint?: array, let?: array, max?: array, min?: array, projection?: array, sort?: array} $queryOptions */
    public function __construct(array $filter, $queryOptions) {}
}

class ReadPreference
{
    /** @param array{hedge?: array} $options */
    public function __construct($mode, array $tagSets, $options) {}
}
}

namespace MongoDB\Driver\Monitoring {

/** @throws \MongoDB\Driver\Exception\InvalidArgumentException */
function mongoc_log($level, string $domain, string $message) {}
}

namespace Pdo {

class Pgsql
{
    public function copyFromFile($tableName, string $filename, $separator, $nullAs, $fields) {}

    public function copyToFile($tableName, string $filename, $separator, $nullAs, $fields) {}
}

class Sqlite
{
    public function loadExtension(string $name) {}
}
}

namespace Swoole {

class SendFile
{
    public function __construct(string $filename) {}
}
}

namespace Swoole\Coroutine\Http {

class Client
{
    public function addFile(string $path, $name, $type, $filename, $offset, $length) {}

    public function download($path, string $file, $offset) {}
}
}

namespace parallel {

function bootstrap(string $file) {}
}
