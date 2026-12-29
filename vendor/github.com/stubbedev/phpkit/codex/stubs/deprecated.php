<?php

namespace {

/** @param object $array */
#[\Deprecated('array_walk() on an object', since: '8.6')]
function array_walk($array, $callback, $arg = \UNKNOWN) {}

/** @param object $array */
#[\Deprecated('array_walk_recursive() on an object', since: '8.6')]
function array_walk_recursive($array, $callback, $arg = \UNKNOWN) {}

/** @param null $dir_handle */
#[\Deprecated('closedir() without a directory', since: '8.5')]
function closedir($dir_handle = \UNKNOWN) {}

/** @param object $array */
#[\Deprecated('current() on an object', since: '8.1')]
function current($array) {}

/** @param false|null $key */
#[\Deprecated('dba_key_split() of false or null', since: '8.4')]
function dba_key_split($key) {}

/** @param object $options */
#[\Deprecated('deflate_init() with an object of options', since: '8.6')]
function deflate_init($encoding, $options) {}

/** @param object $array */
#[\Deprecated('end() on an object', since: '8.1')]
function end($array) {}

#[\Deprecated('fgetcsv() without $escape', since: '8.4')]
function fgetcsv($stream, $length = \UNKNOWN, $separator = \UNKNOWN, $enclosure = \UNKNOWN) {}

#[\Deprecated('the $context of finfo_buffer()', since: '8.5')]
function finfo_buffer($finfo, $string, $flags = \UNKNOWN, $context) {}

#[\Deprecated('fputcsv() without $escape', since: '8.4')]
function fputcsv($stream, $fields, $separator = \UNKNOWN, $enclosure = \UNKNOWN) {}

#[\Deprecated('get_class() without an object', since: '8.3')]
function get_class() {}

#[\Deprecated('get_parent_class() without an object', since: '8.3')]
function get_parent_class() {}

/**
 * @param 'murmur3a'|'murmur3c'|'murmur3f'|'xxh32'|'xxh64'|'xxh3'|'xxh128' $algo
 * @param array{seed: array<mixed>|bool|float|string|null, ...} $options
 */
#[\Deprecated('hash() with a seed that is not an int', since: '8.4')]
function hash($algo, $data, $binary = \UNKNOWN, $options) {}

/**
 * @param 'murmur3a'|'murmur3c'|'murmur3f'|'xxh32'|'xxh64'|'xxh3'|'xxh128' $algo
 * @param array{seed: array<mixed>|bool|float|string|null, ...} $options
 */
#[\Deprecated('hash_file() with a seed that is not an int', since: '8.4')]
function hash_file($algo, $filename, $binary = \UNKNOWN, $options) {}

/**
 * @param 'murmur3a'|'murmur3c'|'murmur3f'|'xxh32'|'xxh64'|'xxh3'|'xxh128' $algo
 * @param array{seed: array<mixed>|bool|float|string|null, ...} $options
 */
#[\Deprecated('hash_init() with a seed that is not an int', since: '8.4')]
function hash_init($algo, $flags = \UNKNOWN, $key = \UNKNOWN, $options) {}

/** @param object $data */
#[\Deprecated('http_build_query() of an object', since: '8.6')]
function http_build_query($data, $numeric_prefix = \UNKNOWN, $arg_separator = \UNKNOWN, $encoding_type = \UNKNOWN) {}

#[\Deprecated('the $num_points of imagefilledpolygon()', since: '8.1')]
function imagefilledpolygon($image, $points, $num_points_or_color, $color) {}

#[\Deprecated('the $num_points of imageopenpolygon()', since: '8.1')]
function imageopenpolygon($image, $points, $num_points_or_color, $color) {}

#[\Deprecated('the $num_points of imagepolygon()', since: '8.1')]
function imagepolygon($image, $points, $num_points_or_color, $color) {}

/** @param object $options */
#[\Deprecated('inflate_init() with an object of options', since: '8.6')]
function inflate_init($encoding, $options) {}

/** @param 'iconv.input_encoding'|'iconv.internal_encoding'|'iconv.output_encoding'|'mbstring.http_input'|'mbstring.http_output'|'mbstring.internal_encoding' $option */
#[\Deprecated('ini_alter() of an iconv or mbstring encoding', since: '7.4')]
function ini_alter($option, $value) {}

/** @param 'auto_detect_line_endings'|'filter.default' $option */
#[\Deprecated('ini_alter() of auto_detect_line_endings or filter.default', since: '8.1')]
function ini_alter($option, $value) {}

/** @param 'assert.active'|'assert.bail'|'assert.callback'|'assert.exception'|'assert.warning' $option */
#[\Deprecated('ini_alter() of an assert setting', since: '8.3')]
function ini_alter($option, $value) {}

/** @param 'session.referer_check'|'session.sid_bits_per_character'|'session.sid_length'|'session.trans_sid_hosts'|'session.trans_sid_tags'|'session.use_only_cookies'|'session.use_trans_sid' $option */
#[\Deprecated('ini_alter() of a setting of session IDs', since: '8.4')]
function ini_alter($option, $value) {}

/** @param 'intl.error_level'|'report_memleaks' $option */
#[\Deprecated('ini_alter() of intl.error_level or report_memleaks', since: '8.5')]
function ini_alter($option, $value) {}

/** @param 'iconv.input_encoding'|'iconv.internal_encoding'|'iconv.output_encoding'|'mbstring.http_input'|'mbstring.http_output'|'mbstring.internal_encoding' $option */
#[\Deprecated('ini_set() of an iconv or mbstring encoding', since: '7.4')]
function ini_set($option, $value) {}

/** @param 'auto_detect_line_endings'|'filter.default' $option */
#[\Deprecated('ini_set() of auto_detect_line_endings or filter.default', since: '8.1')]
function ini_set($option, $value) {}

/** @param 'assert.active'|'assert.bail'|'assert.callback'|'assert.exception'|'assert.warning' $option */
#[\Deprecated('ini_set() of an assert setting', since: '8.3')]
function ini_set($option, $value) {}

/** @param 'session.referer_check'|'session.sid_bits_per_character'|'session.sid_length'|'session.trans_sid_hosts'|'session.trans_sid_tags'|'session.use_only_cookies'|'session.use_trans_sid' $option */
#[\Deprecated('ini_set() of a setting of session IDs', since: '8.4')]
function ini_set($option, $value) {}

/** @param 'intl.error_level'|'report_memleaks' $option */
#[\Deprecated('ini_set() of intl.error_level or report_memleaks', since: '8.5')]
function ini_set($option, $value) {}

/** @param object $array */
#[\Deprecated('key() on an object', since: '8.1')]
function key($array) {}

#[\Deprecated('ldap_connect() with a port', since: '8.3')]
function ldap_connect($uri = \UNKNOWN, $port) {}

/** @param null $value */
#[\Deprecated('mb_check_encoding() without a value', since: '8.1')]
function mb_check_encoding($value = \UNKNOWN, $encoding = \UNKNOWN) {}

/** @param negative-int $width */
#[\Deprecated('mb_strimwidth() to a negative width', since: '8.3')]
function mb_strimwidth($string, $start, $width, $trim_marker = \UNKNOWN, $encoding = \UNKNOWN) {}

/** @param \mysqli $mysql */
#[\Deprecated('mysqli_get_client_info() with a connection', since: '8.1')]
function mysqli_get_client_info($mysql) {}

#[\Deprecated('the $mode of mysqli_store_result()', since: '8.4')]
function mysqli_store_result($mysql, $mode) {}

/** @param object $array */
#[\Deprecated('next() on an object', since: '8.1')]
function next($array) {}

#[\Deprecated('the $key_length of openssl_pkey_derive()', since: '8.5')]
function openssl_pkey_derive($public_key, $private_key, $key_length) {}

/** @param null $connection */
#[\Deprecated('pg_client_encoding() without a connection', since: '8.1')]
function pg_client_encoding($connection = \UNKNOWN) {}

/** @param null $connection */
#[\Deprecated('pg_close() without a connection', since: '8.1')]
function pg_close($connection = \UNKNOWN) {}

/** @param null $connection */
#[\Deprecated('pg_dbname() without a connection', since: '8.1')]
function pg_dbname($connection = \UNKNOWN) {}

/** @param null $connection */
#[\Deprecated('pg_end_copy() without a connection', since: '8.1')]
function pg_end_copy($connection = \UNKNOWN) {}

#[\Deprecated('pg_escape_bytea() without a connection', since: '8.1')]
function pg_escape_bytea($string) {}

#[\Deprecated('pg_escape_identifier() without a connection', since: '8.1')]
function pg_escape_identifier($string) {}

#[\Deprecated('pg_escape_literal() without a connection', since: '8.1')]
function pg_escape_literal($string) {}

#[\Deprecated('pg_escape_string() without a connection', since: '8.1')]
function pg_escape_string($string) {}

#[\Deprecated('pg_execute() without a connection', since: '8.1')]
function pg_execute($statement_name, $params) {}

/** @param null $connection */
#[\Deprecated('pg_host() without a connection', since: '8.1')]
function pg_host($connection = \UNKNOWN) {}

/** @param null $connection */
#[\Deprecated('pg_last_error() without a connection', since: '8.1')]
function pg_last_error($connection = \UNKNOWN) {}

/** @param int|string $oid */
#[\Deprecated('pg_lo_create() without a connection', since: '8.1')]
function pg_lo_create($oid = \UNKNOWN) {}

#[\Deprecated('pg_lo_export() without a connection', since: '8.1')]
function pg_lo_export($oid, $filename) {}

/** @param string $filename */
#[\Deprecated('pg_lo_import() without a connection', since: '8.1')]
function pg_lo_import($filename, $oid = \UNKNOWN) {}

#[\Deprecated('pg_lo_open() without a connection', since: '8.1')]
function pg_lo_open($oid, $mode) {}

#[\Deprecated('pg_lo_unlink() without a connection', since: '8.1')]
function pg_lo_unlink($oid) {}

/** @param null $connection */
#[\Deprecated('pg_options() without a connection', since: '8.1')]
function pg_options($connection = \UNKNOWN) {}

#[\Deprecated('pg_parameter_status() without a connection', since: '8.1')]
function pg_parameter_status($name) {}

/** @param null $connection */
#[\Deprecated('pg_ping() without a connection', since: '8.1')]
function pg_ping($connection = \UNKNOWN) {}

/** @param null $connection */
#[\Deprecated('pg_port() without a connection', since: '8.1')]
function pg_port($connection = \UNKNOWN) {}

#[\Deprecated('pg_prepare() without a connection', since: '8.1')]
function pg_prepare($statement_name, $query) {}

#[\Deprecated('pg_put_line() without a connection', since: '8.1')]
function pg_put_line($query) {}

#[\Deprecated('pg_query() without a connection', since: '8.1')]
function pg_query($query) {}

#[\Deprecated('pg_query_params() without a connection', since: '8.1')]
function pg_query_params($query, $params) {}

#[\Deprecated('pg_set_client_encoding() without a connection', since: '8.1')]
function pg_set_client_encoding($encoding) {}

#[\Deprecated('pg_set_error_verbosity() without a connection', since: '8.1')]
function pg_set_error_verbosity($verbosity) {}

/** @param null $connection */
#[\Deprecated('pg_trace() without a connection', since: '8.1')]
function pg_trace($filename, $mode = \UNKNOWN, $connection = \UNKNOWN) {}

/** @param null $connection */
#[\Deprecated('pg_tty() without a connection', since: '8.1')]
function pg_tty($connection = \UNKNOWN) {}

/** @param null $connection */
#[\Deprecated('pg_untrace() without a connection', since: '8.1')]
function pg_untrace($connection = \UNKNOWN) {}

/** @param null $connection */
#[\Deprecated('pg_version() without a connection', since: '8.1')]
function pg_version($connection = \UNKNOWN) {}

/** @param object $array */
#[\Deprecated('prev() on an object', since: '8.1')]
function prev($array) {}

/** @param null $dir_handle */
#[\Deprecated('readdir() without a directory', since: '8.5')]
function readdir($dir_handle = \UNKNOWN) {}

/** @param object $array */
#[\Deprecated('reset() on an object', since: '8.1')]
function reset($array) {}

/** @param null $dir_handle */
#[\Deprecated('rewinddir() without a directory', since: '8.5')]
function rewinddir($dir_handle = \UNKNOWN) {}

#[\Deprecated('session_set_save_handler() with a callback for each operation', since: '8.4')]
function session_set_save_handler($open, $close, $read, $write, $destroy, $gc, $create_sid = \UNKNOWN, $validate_sid = \UNKNOWN, $update_timestamp = \UNKNOWN) {}

/** @param 'spl_autoload_call' $callback */
#[\Deprecated('spl_autoload_unregister() of spl_autoload_call()', since: '8.5')]
function spl_autoload_unregister($callback) {}

#[\Deprecated('str_getcsv() without $escape', since: '8.4')]
function str_getcsv($string, $separator = \UNKNOWN, $enclosure = \UNKNOWN) {}

#[\Deprecated('stream_context_set_option() with an array of options', since: '8.4')]
function stream_context_set_option($context, $wrapper_or_options) {}

/** @param 256 $error_level */
#[\Deprecated('trigger_error() with E_USER_ERROR', since: '8.4')]
function trigger_error($message, $error_level) {}

/** @param 256 $error_level */
#[\Deprecated('user_error() with E_USER_ERROR', since: '8.4')]
function user_error($message, $error_level) {}

class ArrayIterator
{
    /** @param object $array */
    #[\Deprecated('an object as the array of ArrayIterator', since: '8.5')]
    public function __construct($array, $flags = \UNKNOWN) {}
}

class ArrayObject
{
    /** @param object $array */
    #[\Deprecated('an object as the array of ArrayObject', since: '8.5')]
    public function __construct($array, $flags = \UNKNOWN, $iteratorClass = \UNKNOWN) {}

    /** @param object $array */
    #[\Deprecated('an object as the array of ArrayObject', since: '8.5')]
    public function exchangeArray($array) {}
}

class DatePeriod
{
    /** @param string $start */
    #[\Deprecated('new DatePeriod() of an ISO 8601 text', since: '8.4')]
    public function __construct($start, $interval = \UNKNOWN) {}
}

class FFI
{
    #[\Deprecated('FFI::cast() without an instance', since: '8.3')]
    public static function cast($type, $ptr) {}

    #[\Deprecated('FFI::new() without an instance', since: '8.3')]
    public static function new($type, $owned = \UNKNOWN, $persistent = \UNKNOWN) {}

    #[\Deprecated('FFI::type() without an instance', since: '8.3')]
    public static function type($type) {}
}

class IntlCalendar
{
    #[\Deprecated('IntlCalendar::set() with more than a field', since: '8.4')]
    public function set($year, $month, $dayOfMonth, $hour = \UNKNOWN, $minute = \UNKNOWN, $second = \UNKNOWN) {}
}

class IntlGregorianCalendar
{
    #[\Deprecated('new IntlGregorianCalendar() of a date', since: '8.4')]
    public function __construct($timezoneOrYear = \UNKNOWN, $localeOrMonth = \UNKNOWN, $day, $hour = \UNKNOWN, $minute = \UNKNOWN, $second = \UNKNOWN) {}
}

class ReflectionMethod
{
    #[\Deprecated('new ReflectionMethod() with one argument', since: '8.4')]
    public function __construct($objectOrMethod) {}
}

class ReflectionProperty
{
    #[\Deprecated('ReflectionProperty::setValue() with one argument', since: '8.3')]
    public function setValue($objectOrValue) {}

    /** @param array<mixed>|bool|float|int|string $objectOrValue */
    #[\Deprecated('ReflectionProperty::setValue() without an object or null', since: '8.3')]
    public function setValue($objectOrValue, $value) {}
}

class SQLite3
{
    /** @param false $enable */
    #[\Deprecated('SQLite3::enableExceptions() of false', since: '8.3')]
    public function enableExceptions($enable = \UNKNOWN) {}
}

class SplFileObject
{
    #[\Deprecated('SplFileObject::setCsvControl() without $escape', since: '8.4')]
    public function setCsvControl($separator = \UNKNOWN, $enclosure = \UNKNOWN) {}
}

class finfo
{
    #[\Deprecated('the $context of finfo::buffer()', since: '8.5')]
    public function buffer($string, $flags = \UNKNOWN, $context) {}
}

class mysqli
{
    #[\Deprecated('the $mode of mysqli::store_result()', since: '8.4')]
    public function store_result($mode) {}
}

}
