<?php

namespace {

/**
 * @param callable(string): mixed $callback
 * @throws \ErrorException
 */
function apcu_entry($key, $callback, $ttl) {}

/** @param int<1, max> $length */
function array_chunk($array, $length, $preserve_keys) {}

/**
 * @param int<min, 4611686018427387904> $start_index
 * @param int<0, 1073741823> $count
 * @throws \ValueError
 * @throws \Error
 */
function array_fill($start_index, $count, $value) {}

/** @throws \ValueError */
function array_multisort($array, ...$rest) {}

/** @param non-empty-array $array */
function array_rand($array, $num) {}

/** @param 1|2|3|4|5 $option */
function assert_options($option, $value) {}

/**
 * @param int<2, 36> $from_base
 * @param int<2, 36> $to_base
 */
function base_convert($num, $from_base, $to_base) {}

/**
 * @param decimal-int-string $num1
 * @param decimal-int-string $num2
 * @param int<0, 2147483647>|null $scale
 */
function bcadd($num1, $num2, $scale) {}

/** @param decimal-int-string $num */
function bcceil($num) {}

/**
 * @param decimal-int-string $num1
 * @param decimal-int-string $num2
 * @param int<0, 2147483647>|null $scale
 */
function bccomp($num1, $num2, $scale) {}

/**
 * @throws \ValueError
 * @throws \DivisionByZeroError
 */
function bcdiv($num1, $num2, $scale) {}

/**
 * @throws \ValueError
 * @throws \DivisionByZeroError
 */
function bcdivmod($num1, $num2, $scale) {}

/** @param decimal-int-string $num */
function bcfloor($num) {}

/**
 * @throws \ValueError
 * @throws \DivisionByZeroError
 */
function bcmod($num1, $num2, $scale) {}

/**
 * @param decimal-int-string $num1
 * @param decimal-int-string $num2
 * @param int<0, 2147483647>|null $scale
 */
function bcmul($num1, $num2, $scale) {}

/**
 * @throws \ValueError
 * @throws \DivisionByZeroError
 */
function bcpow($num, $exponent, $scale) {}

/**
 * @throws \ValueError
 * @throws \DivisionByZeroError
 */
function bcpowmod($num, $exponent, $modulus, $scale) {}

/**
 * @param decimal-int-string $num
 * @param int<-1000, 1000> $precision
 */
function bcround($num, $precision, $mode) {}

/** @param int<0, 2147483647>|null $scale */
function bcscale($scale) {}

/** @throws \ValueError */
function bcsqrt($num, $scale) {}

/**
 * @param decimal-int-string $num1
 * @param decimal-int-string $num2
 * @param int<0, 2147483647>|null $scale
 */
function bcsub($num1, $num2, $scale) {}

/** @param non-empty-string $domain */
function bind_textdomain_codeset($domain, $codeset) {}

/** @param non-empty-string $domain */
function bindtextdomain($domain, $directory) {}

/**
 * @param int<0, 11> $level
 * @param 0|1|2 $mode
 * @throws \ErrorException
 */
function brotli_compress($data, $level, $mode, $dict) {}

/**
 * @param int<0, 11> $level
 * @param 0|1|2 $mode
 * @throws \ErrorException
 */
function brotli_compress_init($level, $mode, $dict) {}

/** @throws \ErrorException */
function brotli_uncompress($data, $dict) {}

/**
 * @param int<1, 9> $block_size
 * @param int<0, 250> $work_factor
 */
function bzcompress($data, $block_size, $work_factor) {}

/** @throws \TypeError */
function bzerrno($bz) {}

/** @throws \TypeError */
function bzerror($bz) {}

/** @throws \TypeError */
function bzerrstr($bz) {}

/** @param 'r'|'w' $mode */
function bzopen($file, $mode) {}

/** @param int<0, max> $length */
function bzread($bz, $length) {}

/**
 * @param int<0, 3> $calendar
 * @param int<1, 2147483646> $month
 * @param int<min, 2147483645> $year
 */
function cal_days_in_month($calendar, $month, $year) {}

/** @param int<0, 3> $calendar */
function cal_from_jd($julian_day, $calendar) {}

/** @param int<-1, 3> $calendar */
function cal_info($calendar) {}

/**
 * @param int<0, 3> $calendar
 * @param int<1, 12> $month
 * @param int<1, 31> $day
 * @param int<1, 9999> $year
 */
function cal_to_jd($calendar, $month, $day, $year) {}

/**
 * @param non-empty-string $hostname
 * @param 'A'|'MX'|'NS'|'SOA'|'PTR'|'CNAME'|'AAAA'|'A6'|'SRV'|'NAPTR'|'TXT'|'ANY' $type
 */
function checkdnsrr($hostname, $type) {}

/** @param int<1, max> $length */
function chunk_split($string, $length, $separator) {}

/**
 * @param class-string $class
 * @throws \ErrorException
 */
function class_alias($class, $alias, $autoload) {}

/** @throws \TypeError */
function closedir($dir_handle) {}

/** @param non-empty-string $from */
function copy($from, $to, $context) {}

/** @param 0|1 $mode */
function count($value, $mode) {}

/** @param int<0, 4> $mode */
function count_chars($string, $mode) {}

/** @param non-empty-array $share_options */
function curl_share_init_persistent($share_options) {}

/** @throws \ValueError */
function date_sun_info($timestamp, $latitude, $longitude) {}

/** @param 0|1|2 $returnFormat */
function date_sunrise($timestamp, $returnFormat, $latitude, $longitude, $zenith, $utcOffset) {}

/** @param 0|1|2 $returnFormat */
function date_sunset($timestamp, $returnFormat, $latitude, $longitude, $zenith, $utcOffset) {}

/**
 * @param null $locale
 * @throws \ValueError
 */
function datefmt_create($locale, $dateType, $timeType, $timezone, $calendar, $pattern) {}

/**
 * @param non-empty-string $path
 * @param 'r'|'w'|'c'|'n' $mode
 * @param non-empty-string|null $handler
 * @param int<0, max> $map_size
 * @param int<0, max>|null $flags
 */
function dba_open($path, $mode, $handler, $permission, $map_size, $flags) {}

/**
 * @param non-empty-string $path
 * @param 'r'|'w'|'c'|'n' $mode
 * @param non-empty-string|null $handler
 * @param int<0, max> $map_size
 * @param int<0, max>|null $flags
 */
function dba_popen($path, $mode, $handler, $permission, $map_size, $flags) {}

/** @param non-empty-string $domain */
function dcgettext($domain, $message, $category) {}

/** @param non-empty-string $domain */
function dcngettext($domain, $singular, $plural, $count, $category) {}

/** @param 0|1|2|3|4|5 $flush_mode */
function deflate_add($context, $data, $flush_mode) {}

/** @param -15|15|31 $encoding */
function deflate_init($encoding, $options) {}

/** @param non-empty-string $domain */
function dgettext($domain, $message) {}

/** @param int<1, max> $levels */
function dirname($path, $levels) {}

/** @param non-empty-string $domain */
function dngettext($domain, $singular, $plural, $count) {}

/**
 * @param non-empty-string $hostname
 * @param 'A'|'MX'|'NS'|'SOA'|'PTR'|'CNAME'|'AAAA'|'A6'|'SRV'|'NAPTR'|'TXT'|'ANY' $type
 */
function dns_check_record($hostname, $type) {}

/** @param int<1, 7378697629483820644>|null $year */
function easter_date($year, $mode) {}

/** @param int<1, 7378697629483820644>|null $year */
function easter_days($year, $mode) {}

/** @param non-empty-string $filename */
function exif_imagetype($filename) {}

/** @param non-empty-string $file */
function exif_read_data($file, $required_sections, $as_arrays, $read_thumbnail) {}

/** @param non-empty-string $file */
function exif_thumbnail($file, $width, $height, $image_type) {}

/** @param non-empty-string $separator */
function explode($separator, $string, $limit) {}

/** @param int<0, 9223372036854775806>|null $length */
function fgetcsv($stream, $length, $separator, $enclosure, $escape) {}

/** @param int<1, max>|null $length */
function fgets($stream, $length) {}

/** @param non-empty-string $filename */
function file($filename, $flags, $context) {}

/**
 * @param non-empty-string $filename
 * @param int<0, max>|null $length
 */
function file_get_contents($filename, $use_include_path, $context, $offset, $length) {}

/** @param non-empty-string $filename */
function file_put_contents($filename, $data, $flags, $context) {}

/** @param 0|1|2|4|5 $input_type */
function filter_has_var($input_type, $var_name) {}

/** @param 0|1|2|4|5 $type */
function filter_input($type, $var_name, $filter, $options) {}

/**
 * @param 0|1|2|4|5 $type
 * @param int|array<non-empty-string, mixed> $options
 * @throws \TypeError
 * @throws \ValueError
 */
function filter_input_array($type, $options, $add_empty) {}

/**
 * @param int|array<non-empty-string, mixed> $options
 * @throws \TypeError
 * @throws \ValueError
 */
function filter_var_array($array, $options, $add_empty) {}

/** @param 1|2|3|5|6|7 $operation */
function flock($stream, $operation, $would_block) {}

/** @param non-empty-string $filename */
function fopen($filename, $mode, $use_include_path, $context) {}

/** @param int<1, max> $length */
function fread($stream, $length) {}

/** @param int<1, 2147483647> $timeout */
function ftp_connect($hostname, $port, $timeout) {}

/** @param int<1, 2147483647> $timeout */
function ftp_ssl_connect($hostname, $port, $timeout) {}

/** @param int<0, max> $size */
function ftruncate($stream, $size) {}

/** @throws \ValueError */
function func_get_arg($position) {}

/** @param non-empty-string $url */
function get_headers($url, $associative, $context) {}

/** @param non-empty-string $filename */
function get_meta_tags($filename, $use_include_path) {}

/** @param 'stream'|'stream-context'|'process'|null $type */
function get_resources($type) {}

/** @param \GMP|decimal-int-string|int $num */
function gmp_abs($num) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param \GMP|decimal-int-string|int $num2
 */
function gmp_add($num1, $num2) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param \GMP|decimal-int-string|int $num2
 */
function gmp_and($num1, $num2) {}

/**
 * @param \GMP|decimal-int-string|int $n
 * @param int<0, max> $k
 */
function gmp_binomial($n, $k) {}

/** @param int<0, 137438953408> $index */
function gmp_clrbit($num, $index) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param \GMP|decimal-int-string|int $num2
 */
function gmp_cmp($num1, $num2) {}

/** @param \GMP|decimal-int-string|int $num */
function gmp_com($num) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param int<min, -1>|int<1, max> $num2
 * @param 0|1|2 $rounding_mode
 * @throws \ValueError
 * @throws \DivisionByZeroError
 */
function gmp_div($num1, $num2, $rounding_mode) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param int<min, -1>|int<1, max> $num2
 * @param 0|1|2 $rounding_mode
 * @throws \ValueError
 * @throws \DivisionByZeroError
 */
function gmp_div_q($num1, $num2, $rounding_mode) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param int<min, -1>|int<1, max> $num2
 * @param 0|1|2 $rounding_mode
 * @throws \ValueError
 * @throws \DivisionByZeroError
 */
function gmp_div_qr($num1, $num2, $rounding_mode) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param int<min, -1>|int<1, max> $num2
 * @param 0|1|2 $rounding_mode
 * @throws \ValueError
 * @throws \DivisionByZeroError
 */
function gmp_div_r($num1, $num2, $rounding_mode) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param int<min, -1>|int<1, max> $num2
 * @throws \ValueError
 * @throws \DivisionByZeroError
 */
function gmp_divexact($num1, $num2) {}

/**
 * @param \GMP|decimal-int-string|int $num
 * @param int<1, 1048576> $word_size
 * @param 1|2|4|8|16|5|6|9|10|17|18 $flags
 */
function gmp_export($num, $word_size, $flags) {}

/** @param \GMP|string|int<0, max> $num */
function gmp_fact($num) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param \GMP|decimal-int-string|int $num2
 */
function gmp_gcd($num1, $num2) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param \GMP|decimal-int-string|int $num2
 */
function gmp_gcdext($num1, $num2) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param \GMP|decimal-int-string|int $num2
 */
function gmp_hamdist($num1, $num2) {}

/**
 * @param 1 $word_size
 * @param 1|2|4|8|16|5|6|9|10|17|18 $flags
 */
function gmp_import($data, $word_size, $flags) {}

/**
 * @param decimal-int-string|int $num
 * @param 0|10 $base
 */
function gmp_init($num, $base) {}

/** @param \GMP|decimal-int-string|int $num */
function gmp_intval($num) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param int<min, -1>|int<1, max> $num2
 * @throws \ValueError
 * @throws \DivisionByZeroError
 */
function gmp_invert($num1, $num2) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param \GMP|decimal-int-string|int $num2
 */
function gmp_jacobi($num1, $num2) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param \GMP|decimal-int-string|int $num2
 */
function gmp_kronecker($num1, $num2) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param \GMP|decimal-int-string|int $num2
 */
function gmp_lcm($num1, $num2) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param \GMP|decimal-int-string|int $num2
 */
function gmp_legendre($num1, $num2) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param int<min, -1>|int<1, max> $num2
 * @throws \ValueError
 * @throws \DivisionByZeroError
 */
function gmp_mod($num1, $num2) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param \GMP|decimal-int-string|int $num2
 */
function gmp_mul($num1, $num2) {}

/** @param \GMP|decimal-int-string|int $num */
function gmp_neg($num) {}

/** @param \GMP|decimal-int-string|int $num */
function gmp_nextprime($num) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param \GMP|decimal-int-string|int $num2
 */
function gmp_or($num1, $num2) {}

/** @param \GMP|decimal-int-string|int $num */
function gmp_perfect_power($num) {}

/** @param \GMP|decimal-int-string|int $num */
function gmp_perfect_square($num) {}

/** @param \GMP|decimal-int-string|int $num */
function gmp_popcount($num) {}

/**
 * @param \GMP|decimal-int-string|int $num
 * @param int<0, max> $exponent
 */
function gmp_pow($num, $exponent) {}

/**
 * @param \GMP|decimal-int-string|int $num
 * @param int<0, max> $exponent
 * @param int<min, -1>|int<1, max> $modulus
 * @throws \ValueError
 * @throws \DivisionByZeroError
 */
function gmp_powm($num, $exponent, $modulus) {}

/** @param \GMP|decimal-int-string|int $num */
function gmp_prob_prime($num, $repetitions) {}

/** @param int<1, 2147483647> $bits */
function gmp_random_bits($bits) {}

/**
 * @param \GMP|decimal-int-string|int $min
 * @param \GMP|decimal-int-string|int $max
 */
function gmp_random_range($min, $max) {}

/** @param \GMP|decimal-int-string|int $seed */
function gmp_random_seed($seed) {}

/**
 * @param int<0, max> $num
 * @param int<1, 4294967295> $nth
 */
function gmp_root($num, $nth) {}

/**
 * @param int<0, max> $num
 * @param int<1, 4294967295> $nth
 */
function gmp_rootrem($num, $nth) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param int<0, 137438953408> $start
 */
function gmp_scan0($num1, $start) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param int<0, 137438953408> $start
 */
function gmp_scan1($num1, $start) {}

/** @param int<0, 137438953408> $index */
function gmp_setbit($num, $index, $value) {}

/** @param \GMP|decimal-int-string|int $num */
function gmp_sign($num) {}

/** @param int<0, max> $num */
function gmp_sqrt($num) {}

/** @param int<0, max> $num */
function gmp_sqrtrem($num) {}

/**
 * @param \GMP|decimal-int-string|int $num
 * @param int<2, 62>|int<-36, -2> $base
 */
function gmp_strval($num, $base) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param \GMP|decimal-int-string|int $num2
 */
function gmp_sub($num1, $num2) {}

/**
 * @param \GMP|decimal-int-string|int $num
 * @param int<0, 137438953408> $index
 */
function gmp_testbit($num, $index) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param \GMP|decimal-int-string|int $num2
 */
function gmp_xor($num1, $num2) {}

/** @throws \TypeError */
function gnupg_clearencryptkeys($res) {}

/** @throws \TypeError */
function gnupg_geterrorinfo($res) {}

/**
 * @param array $options
 * @throws \TypeError
 */
function gnupg_init($options) {}

/**
 * @param int<0, 2147483647> $size
 * @param 0|1|2 $type
 * @param 0 $offset
 */
function grapheme_extract($haystack, $size, $type, $offset, $next) {}

/**
 * @param int<1, 1073741823> $insertion_cost
 * @param int<1, 1073741823> $replacement_cost
 * @param int<1, 1073741823> $deletion_cost
 */
function grapheme_levenshtein($string1, $string2, $insertion_cost, $replacement_cost, $deletion_cost, $locale) {}

/** @param int<1, 1073741823> $length */
function grapheme_str_split($string, $length) {}

/** @param 0 $offset */
function grapheme_stripos($haystack, $needle, $offset, $locale) {}

/** @param 0 $offset */
function grapheme_strpos($haystack, $needle, $offset, $locale) {}

/** @param 0 $offset */
function grapheme_strripos($haystack, $needle, $offset, $locale) {}

/** @param 0 $offset */
function grapheme_strrpos($haystack, $needle, $offset, $locale) {}

/**
 * @param int<-2147483648, 2147483647> $offset
 * @param int<-2147483648, 2147483647>|null $length
 */
function grapheme_substr($string, $offset, $length, $locale) {}

/**
 * @param int<-1, 9> $level
 * @param -15|15|31 $encoding
 */
function gzcompress($data, $level, $encoding) {}

/** @param int<0, max> $max_length */
function gzdecode($data, $max_length) {}

/**
 * @param int<-1, 9> $level
 * @param -15|15|31 $encoding
 */
function gzdeflate($data, $level, $encoding) {}

/**
 * @param int<-1, 9> $level
 * @param -15|15|31 $encoding
 */
function gzencode($data, $level, $encoding) {}

/** @param non-empty-string $filename */
function gzfile($filename, $use_include_path) {}

/** @param int<1, max>|null $length */
function gzgets($stream, $length) {}

/** @param int<0, max> $max_length */
function gzinflate($data, $max_length) {}

/** @param non-empty-string $filename */
function gzopen($filename, $mode, $use_include_path) {}

/** @param int<1, max> $length */
function gzread($stream, $length) {}

/** @param int<0, max> $max_length */
function gzuncompress($data, $max_length) {}

/**
 * @param 'md5'|'sha1'|'sha256'|'sha384'|'sha512'|'crc32b'|'xxh3'|'xxh128'|'xxh64' $algo
 * @param non-empty-string $filename
 */
function hash_file($algo, $filename, $binary, $options) {}

/**
 * @param callable(): mixed $callback
 * @throws \ErrorException
 */
function header_register_callback($callback) {}

/**
 * @param non-empty-string $domain
 * @param 1 $variant
 */
function idn_to_ascii($domain, $flags, $variant, $idna_info) {}

/**
 * @param non-empty-string $domain
 * @param 1 $variant
 */
function idn_to_utf8($domain, $flags, $variant, $idna_info) {}

/** @throws \ErrorException */
function igbinary_unserialize($str) {}

/** @throws \ValueError */
function imageaffinematrixconcat($matrix1, $matrix2) {}

/** @throws \ValueError */
function imageaffinematrixget($type, $options) {}

/**
 * @param int<-1, 100> $quality
 * @param int<-1, 10> $speed
 */
function imageavif($image, $file, $quality, $speed) {}

/**
 * @param int<0, 255> $red
 * @param int<0, 255> $green
 * @param int<0, 255> $blue
 */
function imagecolorallocate($image, $red, $green, $blue) {}

/**
 * @param int<0, 255> $red
 * @param int<0, 255> $green
 * @param int<0, 255> $blue
 * @param int<0, 127> $alpha
 */
function imagecolorallocatealpha($image, $red, $green, $blue, $alpha) {}

/**
 * @param int<0, 255> $red
 * @param int<0, 255> $green
 * @param int<0, 255> $blue
 */
function imagecolorclosest($image, $red, $green, $blue) {}

/**
 * @param int<0, 255> $red
 * @param int<0, 255> $green
 * @param int<0, 255> $blue
 * @param int<0, 127> $alpha
 */
function imagecolorclosestalpha($image, $red, $green, $blue, $alpha) {}

/**
 * @param int<0, 255> $red
 * @param int<0, 255> $green
 * @param int<0, 255> $blue
 */
function imagecolorclosesthwb($image, $red, $green, $blue) {}

/**
 * @param int<0, 255> $red
 * @param int<0, 255> $green
 * @param int<0, 255> $blue
 */
function imagecolorexact($image, $red, $green, $blue) {}

/**
 * @param int<0, 255> $red
 * @param int<0, 255> $green
 * @param int<0, 255> $blue
 * @param int<0, 127> $alpha
 */
function imagecolorexactalpha($image, $red, $green, $blue, $alpha) {}

/**
 * @param int<0, 255> $red
 * @param int<0, 255> $green
 * @param int<0, 255> $blue
 */
function imagecolorresolve($image, $red, $green, $blue) {}

/**
 * @param int<0, 255> $red
 * @param int<0, 255> $green
 * @param int<0, 255> $blue
 * @param int<0, 127> $alpha
 */
function imagecolorresolvealpha($image, $red, $green, $blue, $alpha) {}

/**
 * @param int<0, 255> $red
 * @param int<0, 255> $green
 * @param int<0, 255> $blue
 * @param int<0, 127> $alpha
 */
function imagecolorset($image, $color, $red, $green, $blue, $alpha) {}

/**
 * @param int<1, max> $dst_width
 * @param int<1, max> $dst_height
 */
function imagecopyresized($dst_image, $src_image, $dst_x, $dst_y, $src_x, $src_y, $dst_width, $dst_height, $src_width, $src_height) {}

/**
 * @param int<1, 65535> $width
 * @param int<1, 32767> $height
 */
function imagecreate($width, $height) {}

/** @param non-empty-string $filename */
function imagecreatefromavif($filename) {}

/** @param non-empty-string $filename */
function imagecreatefrombmp($filename) {}

/** @param non-empty-string $filename */
function imagecreatefromgd($filename) {}

/** @param non-empty-string $filename */
function imagecreatefromgd2($filename) {}

/**
 * @param non-empty-string $filename
 * @param int<1, max> $width
 * @param int<1, max> $height
 */
function imagecreatefromgd2part($filename, $x, $y, $width, $height) {}

/** @param non-empty-string $filename */
function imagecreatefromgif($filename) {}

/** @param non-empty-string $filename */
function imagecreatefromjpeg($filename) {}

/** @param non-empty-string $filename */
function imagecreatefrompng($filename) {}

/** @param non-empty-string $filename */
function imagecreatefromtga($filename) {}

/** @param non-empty-string $filename */
function imagecreatefromwbmp($filename) {}

/** @param non-empty-string $filename */
function imagecreatefromwebp($filename) {}

/** @param non-empty-string $filename */
function imagecreatefromxbm($filename) {}

/** @param non-empty-string $filename */
function imagecreatefromxpm($filename) {}

/**
 * @param int<1, 23000> $width
 * @param int<1, 23000> $height
 */
function imagecreatetruecolor($width, $height) {}

/** @param 0|1|2|3|4|5 $mode */
function imagecropauto($image, $mode, $threshold, $color) {}

/** @param int<3, max> $num_points_or_color */
function imagefilledpolygon($image, $points, $num_points_or_color, $color) {}

/** @param 0|1|2|3|4|5|6|7|8|9|10|11|12 $filter */
function imagefilter($image, $filter, ...$args) {}

/** @param 1|2|3 $mode */
function imageflip($image, $mode) {}

/**
 * @param float<0.0, 1000000.0>|int $size
 * @param float<-360.0, 360.0>|int $angle
 */
function imageftbbox($size, $angle, $font_filename, $string, $options) {}

/** @param int<-1, 100> $quality */
function imagejpeg($image, $file, $quality) {}

/** @param non-empty-string $filename */
function imageloadfont($filename) {}

/** @param int<3, max> $num_points_or_color */
function imageopenpolygon($image, $points, $num_points_or_color, $color) {}

/** @param int<-1, 9> $quality */
function imagepng($image, $file, $quality, $filters) {}

/** @param int<3, max> $num_points_or_color */
function imagepolygon($image, $points, $num_points_or_color, $color) {}

/**
 * @param int<0, 4294967295>|null $resolution_x
 * @param int<0, 4294967295>|null $resolution_y
 */
function imageresolution($image, $resolution_x, $resolution_y) {}

/**
 * @param int<1, 2147483647> $width
 * @param int<1, 2147483647> $height
 */
function imagescale($image, $width, $height, $mode) {}

/** @param non-empty-array $style */
function imagesetstyle($image, $style) {}

/** @param int<1, 2147483647> $num_colors */
function imagetruecolortopalette($image, $dither, $num_colors) {}

/**
 * @param float<0.0, 1000000.0>|int $size
 * @param float<-360.0, 360.0>|int $angle
 */
function imagettfbbox($size, $angle, $font_filename, $string, $options) {}

/** @param int<-1, max> $quality */
function imagewebp($image, $file, $quality) {}

/**
 * @param non-empty-string $to
 * @param non-empty-string $subject
 */
function imap_mail($to, $subject, $message, $additional_headers, $cc, $bcc, $return_path) {}

/** @throws \TypeError */
function imap_mail_compose($envelope, $bodies) {}

/** @param 0|1|2|3|4|5 $flush_mode */
function inflate_add($context, $data, $flush_mode) {}

/** @param -15|15|31 $encoding */
function inflate_init($encoding, $options) {}

/**
 * @param decimal-int-string $shorthand
 * @throws \ErrorException
 */
function ini_parse_quantity($shorthand) {}

/**
 * @param int<0, 23> $field
 * @param int<-2147483648, 2147483647> $value
 */
function intlcal_add($calendar, $field, $value) {}

/** @param int<0, 23>|null $field */
function intlcal_clear($calendar, $field) {}

/** @param int<0, 23> $field */
function intlcal_field_difference($calendar, $timestamp, $field) {}

/** @param int<0, 23> $field */
function intlcal_get($calendar, $field) {}

/** @param int<0, 23> $field */
function intlcal_get_actual_maximum($calendar, $field) {}

/** @param int<0, 23> $field */
function intlcal_get_actual_minimum($calendar, $field) {}

/** @param int<1, 7> $dayOfWeek */
function intlcal_get_day_of_week_type($calendar, $dayOfWeek) {}

/** @param int<0, 23> $field */
function intlcal_get_greatest_minimum($calendar, $field) {}

/** @param int<0, 23> $field */
function intlcal_get_least_maximum($calendar, $field) {}

/** @param 0|1 $type */
function intlcal_get_locale($calendar, $type) {}

/** @param int<0, 23> $field */
function intlcal_get_maximum($calendar, $field) {}

/** @param int<0, 23> $field */
function intlcal_get_minimum($calendar, $field) {}

/** @param int<1, 7> $dayOfWeek */
function intlcal_get_weekend_transition($calendar, $dayOfWeek) {}

/** @param int<0, 23> $field */
function intlcal_is_set($calendar, $field) {}

/**
 * @param int<0, 23> $field
 * @param bool|int<-2147483648, 2147483647> $value
 */
function intlcal_roll($calendar, $field, $value) {}

/**
 * @param int<-2147483648, 2147483647> $year
 * @param int<-2147483648, 2147483647> $month
 * @param int<-2147483648, 2147483647> $dayOfMonth
 * @param int<-2147483648, 2147483647> $hour
 * @param int<-2147483648, 2147483647> $minute
 * @param int<-2147483648, 2147483647> $second
 */
function intlcal_set($calendar, $year, $month, $dayOfMonth, $hour, $minute, $second) {}

/** @param int<1, 7> $dayOfWeek */
function intlcal_set_first_day_of_week($calendar, $dayOfWeek) {}

/** @param int<1, 7> $days */
function intlcal_set_minimal_days_in_first_week($calendar, $days) {}

/** @param 0|1 $option */
function intlcal_set_repeated_wall_time_option($calendar, $option) {}

/** @param 0|1|2 $option */
function intlcal_set_skipped_wall_time_option($calendar, $option) {}

/** @throws \TypeError */
function intlgregcal_create_instance($timezoneOrYear, $localeOrMonth, $day, $hour, $minute, $second) {}

/** @param string|int<-2147483648, 2147483647>|null $countryOrRawOffset */
function intltz_create_enumeration($countryOrRawOffset) {}

/**
 * @param 0|1|2 $type
 * @param int<-2147483648, 2147483647>|null $rawOffset
 */
function intltz_create_time_zone_id_enumeration($type, $region, $rawOffset) {}

/** @param int<-2147483648, 2147483647> $offset */
function intltz_get_equivalent_id($timezoneId, $offset) {}

/** @throws \ValueError */
function jdtojewish($julian_day, $hebrew, $flags) {}

/** @param int<-2147483648, 2147483647> $year */
function jewishtojd($month, $day, $year) {}

/** @param int<1, 2147483647> $depth */
function json_decode($json, $associative, $depth, $flags) {}

/** @param int<-2147483648, 2147483647> $depth */
function json_encode($value, $flags, $depth) {}

/**
 * @param int<1, 2147483647> $depth
 * @param 0|1048576 $flags
 */
function json_validate($json, $depth, $flags) {}

/** @param int<1, 65535> $port */
function ldap_connect($uri, $port) {}

/** @throws \ArgumentCountError */
function ldap_get_option($ldap, $option, $value) {}

/** @throws \ValueError */
function ldap_list($ldap, $base, $filter, $attributes, $attributes_only, $sizelimit, $timelimit, $deref, $controls) {}

/** @throws \ValueError */
function ldap_read($ldap, $base, $filter, $attributes, $attributes_only, $sizelimit, $timelimit, $deref, $controls) {}

/** @throws \ValueError */
function ldap_search($ldap, $base, $filter, $attributes, $attributes_only, $sizelimit, $timelimit, $deref, $controls) {}

/** @throws \ValueError */
function ldap_set_option($ldap, $option, $value) {}

/**
 * @param callable(\LDAP\Connection, string): mixed|null $callback
 * @throws \ErrorException
 */
function ldap_set_rebind_proc($ldap, $callback) {}

/**
 * @param callable(string|null, string|null, array<mixed>): mixed|null $resolver_function
 * @throws \ErrorException
 */
function libxml_set_external_entity_loader($resolver_function) {}

/**
 * @param array<string> $languageTag
 * @throws \TypeError
 */
function locale_lookup($languageTag, $locale, $canonicalize, $defaultLocale) {}

/** @throws \ErrorException */
function lzf_decompress($string) {}

/** @throws \TypeError */
function mailparse_msg_free($fp) {}

/** @throws \TypeError */
function mailparse_msg_get_part_data($fp) {}

/** @throws \TypeError */
function mailparse_msg_get_structure($fp) {}

/** @param non-empty-string $filename */
function mailparse_msg_parse_file($filename) {}

/** @throws \TypeError */
function mailparse_test($header) {}

/** @param 0|1|2|3|4|5|6|7 $mode */
function mb_convert_case($string, $mode, $encoding) {}

/** @param non-empty-array|non-empty-string|null $from_encoding */
function mb_convert_encoding($string, $to_encoding, $from_encoding) {}

/** @throws \ValueError */
function mb_convert_variables($to_encoding, $from_encoding, $var, ...$vars) {}

/** @param non-empty-array|non-empty-string|null $encodings */
function mb_detect_encoding($string, $encodings, $strict) {}

/** @throws \ValueError */
function mb_detect_order($encoding) {}

/**
 * @param 'UTF-8' $charset
 * @param 'B'|'Q' $transfer_encoding
 * @throws \ErrorException
 * @throws \ValueError
 */
function mb_encode_mimeheader($string, $charset, $transfer_encoding, $newline, $indent) {}

/** @param non-empty-string $pattern */
function mb_ereg($pattern, $string, $matches) {}

/** @param null $options */
function mb_ereg_match($pattern, $string, $options) {}

/** @param null $options */
function mb_ereg_replace($pattern, $replacement, $string, $options) {}

/** @param null $options */
function mb_ereg_replace_callback($pattern, $callback, $string, $options) {}

/**
 * @throws \Error
 * @throws \ValueError
 */
function mb_ereg_search($pattern, $options) {}

/**
 * @throws \Error
 * @throws \ValueError
 */
function mb_ereg_search_getregs() {}

/**
 * @param non-empty-string|null $pattern
 * @param null $options
 */
function mb_ereg_search_init($string, $pattern, $options) {}

/**
 * @throws \Error
 * @throws \ValueError
 */
function mb_ereg_search_pos($pattern, $options) {}

/**
 * @throws \Error
 * @throws \ValueError
 */
function mb_ereg_search_regs($pattern, $options) {}

/**
 * @throws \Error
 * @throws \ValueError
 */
function mb_ereg_search_setpos($offset) {}

/** @param non-empty-string $pattern */
function mb_eregi($pattern, $string, $matches) {}

/** @param null $options */
function mb_eregi_replace($pattern, $replacement, $string, $options) {}

/** @param 'G'|'P'|'C'|'S'|'I'|'L'|'g'|'p'|'c'|'s'|'i'|'l'|null $type */
function mb_http_input($type) {}

/** @param 'neutral'|'uni'|'ja'|'en'|null $language */
function mb_language($language) {}

/** @param non-empty-string $string */
function mb_ord($string, $encoding) {}

/** @param 'UTF-8'|null $encoding */
function mb_regex_encoding($encoding) {}

/** @throws \ValueError */
function mb_regex_set_options($options) {}

/** @throws \TypeError */
function mb_send_mail($to, $subject, $message, $additional_headers, $additional_params) {}

/**
 * @param int<min, 1048576> $length
 * @throws \Error
 */
function mb_str_pad($string, $length, $pad_string, $pad_type, $encoding) {}

/** @param int<1, 1048576> $length */
function mb_str_split($string, $length, $encoding) {}

/** @param 'none'|'long'|'entity'|int<1, 55295>|null $substitute_character */
function mb_substitute_character($substitute_character) {}

/**
 * @param int<-9223372036854775807, max> $start
 * @param int<-9223372036854775807, max>|null $length
 */
function mb_substr($string, $start, $length, $encoding) {}

/** @param non-empty-string $needle */
function mb_substr_count($haystack, $needle, $encoding) {}

/** @param non-empty-string $filename */
function md5_file($filename, $binary) {}

/** @throws \ArgumentCountError */
function memcache_connect($host, $port, $timeout, $unused4, $unused5, $unused6, $unused7, $unugsed8) {}

/** @throws \ArgumentCountError */
function memcache_pconnect($host, $port, $timeout, $unused4, $unused5, $unused6, $unused7, $unugsed8) {}

/** @param int<0, max> $max_phonemes */
function metaphone($string, $max_phonemes) {}

/** @param int<1, 8>|int<10, 17>|int<19, 28> $algo */
function mhash($algo, $data, $key) {}

/** @param int<1, 1048576> $length */
function mhash_keygen_s2k($algo, $password, $salt, $length) {}

/** @param non-empty-string $filename */
function mime_content_type($filename) {}

/**
 * @throws \Error
 * @throws \TypeError
 */
function msgfmt_format_message($locale, $pattern, $values) {}

/**
 * @throws \ErrorException
 * @throws \Error
 * @throws \TypeError
 */
function msgpack_unpack($str, $object) {}

/** @throws \ErrorException */
function msgpack_unserialize($str, $object) {}

/** @throws \TypeError */
function mysqli_poll($read, $error, $reject, $seconds, $microseconds) {}

/** @param \Throwable $exception */
function newrelic_exception_handler($exception) {}

/**
 * @param callable(): mixed $callback
 * @throws \ArgumentCountError
 */
function newrelic_record_datastore_segment($callback, $parameters) {}

/** @param 4|8|16|32|48 $form */
function normalizer_is_normalized($string, $form) {}

/** @param 4|8|16|32|48 $form */
function normalizer_normalize($string, $form) {}

/** @param 0|1|2|3 $type */
function numfmt_format($formatter, $num, $type) {}

/** @param 1|2|3 $type */
function numfmt_parse($formatter, $string, $type, $offset) {}

/** @param callable(array<mixed>): string $callback */
function newrelic_set_error_group_callback($callback) {}

/**
 * @param callable(string, int): mixed|null $callback
 * @throws \ErrorException
 */
function ob_start($callback, $chunk_size, $flags) {}

/** @throws \TypeError */
function oci_bind_array_by_name($statement, $param, $var, $max_array_length, $max_item_length, $type) {}

/** @throws \TypeError */
function oci_bind_by_name($statement, $param, $var, $max_length, $type) {}

/** @throws \TypeError */
function oci_cancel($statement) {}

/** @throws \TypeError */
function oci_close($connection) {}

/** @throws \TypeError */
function oci_commit($connection) {}

/** @throws \TypeError */
function oci_define_by_name($statement, $column, $var, $type) {}

/** @throws \TypeError */
function oci_error($connection_or_statement) {}

/** @throws \TypeError */
function oci_execute($statement, $mode) {}

/** @throws \TypeError */
function oci_fetch($statement) {}

/** @throws \TypeError */
function oci_fetch_all($statement, $output, $offset, $limit, $flags) {}

/** @throws \TypeError */
function oci_fetch_array($statement, $mode) {}

/** @throws \TypeError */
function oci_fetch_assoc($statement) {}

/** @throws \TypeError */
function oci_fetch_object($statement, $mode) {}

/** @throws \TypeError */
function oci_fetch_row($statement) {}

/** @throws \TypeError */
function oci_field_is_null($statement, $column) {}

/** @throws \TypeError */
function oci_field_name($statement, $column) {}

/** @throws \TypeError */
function oci_field_precision($statement, $column) {}

/** @throws \TypeError */
function oci_field_scale($statement, $column) {}

/** @throws \TypeError */
function oci_field_size($statement, $column) {}

/** @throws \TypeError */
function oci_field_type($statement, $column) {}

/** @throws \TypeError */
function oci_field_type_raw($statement, $column) {}

/** @throws \TypeError */
function oci_free_cursor($statement) {}

/** @throws \TypeError */
function oci_free_statement($statement) {}

/** @throws \TypeError */
function oci_get_implicit_resultset($statement) {}

/** @throws \TypeError */
function oci_new_collection($connection, $type_name, $schema) {}

/** @throws \TypeError */
function oci_new_cursor($connection) {}

/** @throws \TypeError */
function oci_new_descriptor($connection, $type) {}

/** @throws \TypeError */
function oci_num_fields($statement) {}

/** @throws \TypeError */
function oci_num_rows($statement) {}

/** @throws \TypeError */
function oci_parse($connection, $sql) {}

/**
 * @param non-empty-string $username
 * @param non-empty-string $old_password
 * @param non-empty-string $new_password
 * @throws \TypeError
 * @throws \ValueError
 */
function oci_password_change(mixed $connection, $username, $old_password, $new_password) {}

/** @throws \TypeError */
function oci_register_taf_callback($connection, $callback) {}

/** @throws \TypeError */
function oci_result($statement, $column) {}

/** @throws \TypeError */
function oci_rollback($connection) {}

/** @throws \TypeError */
function oci_server_version($connection) {}

/** @throws \TypeError */
function oci_set_action($connection, $action) {}

/** @throws \TypeError */
function oci_set_call_timeout($connection, $timeout) {}

/** @throws \TypeError */
function oci_set_client_identifier($connection, $client_id) {}

/** @throws \TypeError */
function oci_set_client_info($connection, $client_info) {}

/** @throws \TypeError */
function oci_set_db_operation($connection, $action) {}

/** @throws \TypeError */
function oci_set_module_name($connection, $name) {}

/** @throws \TypeError */
function oci_set_prefetch($statement, $rows) {}

/** @throws \TypeError */
function oci_set_prefetch_lob($statement, $prefetch_lob_size) {}

/** @throws \TypeError */
function oci_statement_type($statement) {}

/** @throws \TypeError */
function oci_unregister_taf_callback($connection) {}

/** @throws \TypeError */
function ocibindbyname($statement, $param, $var, $max_length, $type) {}

/** @throws \TypeError */
function ocicancel($statement) {}

/** @throws \TypeError */
function ocicolumnisnull($statement, $column) {}

/** @throws \TypeError */
function ocicolumnname($statement, $column) {}

/** @throws \TypeError */
function ocicolumnprecision($statement, $column) {}

/** @throws \TypeError */
function ocicolumnscale($statement, $column) {}

/** @throws \TypeError */
function ocicolumnsize($statement, $column) {}

/** @throws \TypeError */
function ocicolumntype($statement, $column) {}

/** @throws \TypeError */
function ocicolumntyperaw($statement, $column) {}

/** @throws \TypeError */
function ocicommit($connection) {}

/** @throws \TypeError */
function ocidefinebyname($statement, $column, $var, $type) {}

/** @throws \TypeError */
function ocierror($connection_or_statement) {}

/** @throws \TypeError */
function ociexecute($statement, $mode) {}

/** @throws \TypeError */
function ocifetch($statement) {}

/** @throws \TypeError */
function ocifetchinto($statement, $result, $mode) {}

/** @throws \TypeError */
function ocifetchstatement($statement, $output, $offset, $limit, $flags) {}

/** @throws \TypeError */
function ocifreecursor($statement) {}

/** @throws \TypeError */
function ocifreestatement($statement) {}

/** @throws \TypeError */
function ocilogoff($connection) {}

/** @throws \TypeError */
function ocinewcollection($connection, $type_name, $schema) {}

/** @throws \TypeError */
function ocinewcursor($connection) {}

/** @throws \TypeError */
function ocinewdescriptor($connection, $type) {}

/** @throws \TypeError */
function ocinumcols($statement) {}

/** @throws \TypeError */
function ociparse($connection, $sql) {}

/**
 * @param non-empty-string $username
 * @param non-empty-string $old_password
 * @param non-empty-string $new_password
 * @throws \TypeError
 * @throws \ValueError
 */
function ocipasswordchange(mixed $connection, $username, $old_password, $new_password) {}

/** @throws \TypeError */
function ociresult($statement, $column) {}

/** @throws \TypeError */
function ocirollback($connection) {}

/** @throws \TypeError */
function ocirowcount($statement) {}

/** @throws \TypeError */
function ociserverversion($connection) {}

/** @throws \TypeError */
function ocisetprefetch($statement, $rows) {}

/** @throws \TypeError */
function ocistatementtype($statement) {}

/** @throws \ValueError */
function odbc_connect($dsn, $user, $password, $cursor_option) {}

/** @throws \ValueError */
function odbc_pconnect($dsn, $user, $password, $cursor_option) {}

/** @throws \ErrorException */
function opcache_compile_file($filename) {}

/** @param non-empty-string $cipher_algo */
function openssl_cipher_iv_length($cipher_algo) {}

/** @param non-empty-string $cipher_algo */
function openssl_cipher_key_length($cipher_algo) {}

/**
 * @param \OpenSSLCertificate|string $certificate
 * @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $private_key
 */
function openssl_cms_sign($input_filename, $output_filename, $certificate, $private_key, $headers, $flags, $encoding, $untrusted_certificates_filename) {}

/** @throws \ArgumentCountError */
function openssl_cms_verify($input_filename, $flags, $certificates, $ca_info, $untrusted_certificates_filename, $content, $pk7, $sigfile, $encoding) {}

/** @param non-empty-string $cipher_algo */
function openssl_decrypt($data, $cipher_algo, $passphrase, $options, $iv, $tag, $aad) {}

/** @param int<0, 2147483647> $tag_length */
function openssl_encrypt($data, $cipher_algo, $passphrase, $options, $iv, $tag, $aad, $tag_length) {}

/** @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $private_key */
function openssl_get_privatekey($private_key, $passphrase) {}

/** @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $public_key */
function openssl_get_publickey($public_key) {}

/** @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $private_key */
function openssl_open($data, $output, $encrypted_key, $private_key, $cipher_algo, $iv) {}

/**
 * @param int<1, 2147483647> $key_length
 * @param int<1, 2147483647> $iterations
 */
function openssl_pbkdf2($password, $salt, $key_length, $iterations, $digest_algo) {}

/**
 * @param \OpenSSLCertificate|string $certificate
 * @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $private_key
 */
function openssl_pkcs7_sign($input_filename, $output_filename, $certificate, $private_key, $headers, $flags, $untrusted_certificates_filename) {}

/** @throws \ErrorException */
function openssl_pkcs7_verify($input_filename, $flags, $signers_certificates_filename, $ca_info, $untrusted_certificates_filename, $content, $output_filename) {}

/**
 * @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $public_key
 * @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $private_key
 * @param int<0, max> $key_length
 */
function openssl_pkey_derive($public_key, $private_key, $key_length) {}

/** @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $key */
function openssl_pkey_export($key, $output, $passphrase, $options) {}

/** @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $key */
function openssl_pkey_export_to_file($key, $output_filename, $passphrase, $options) {}

/** @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $private_key */
function openssl_pkey_get_private($private_key, $passphrase) {}

/** @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $public_key */
function openssl_pkey_get_public($public_key) {}

/** @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $private_key */
function openssl_private_decrypt($data, $decrypted_data, $private_key, $padding, $digest_algo) {}

/** @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $private_key */
function openssl_private_encrypt($data, $encrypted_data, $private_key, $padding) {}

/** @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $public_key */
function openssl_public_decrypt($data, $decrypted_data, $public_key, $padding) {}

/** @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $public_key */
function openssl_public_encrypt($data, $encrypted_data, $public_key, $padding, $digest_algo) {}

/** @param int<1, 2147483647> $length */
function openssl_random_pseudo_bytes($length, $strong_result) {}

/** @param non-empty-array $public_key */
function openssl_seal($data, $sealed_data, $encrypted_keys, $public_key, $cipher_algo, $iv) {}

/** @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $private_key */
function openssl_sign($data, $signature, $private_key, $algorithm, $padding) {}

/** @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $public_key */
function openssl_verify($data, $signature, $public_key, $algorithm, $padding) {}

/**
 * @param array<scalar|null|\Stringable> $ca_info
 * @throws \ErrorException
 * @throws \Error
 */
function openssl_x509_checkpurpose($certificate, $purpose, $ca_info, $untrusted_certificates_file) {}

/**
 * @param non-empty-string $filename
 * @param 0|1|2 $scanner_mode
 */
function parse_ini_file($filename, $process_sections, $scanner_mode) {}

/**
 * @param 0|1|2 $scanner_mode
 * @throws \ErrorException
 */
function parse_ini_string($ini_string, $process_sections, $scanner_mode) {}

/** @param int<-1, 7> $component */
function parse_url($url, $component) {}

/** @param '2y'|'argon2i'|'argon2id'|null $algo */
function password_hash($password, $algo, $options) {}

/** @param 0|1|2 $mode */
function pcntl_getpriority($process_id, $mode) {}

/** @param 0|1|2 $mode */
function pcntl_setpriority($priority, $process_id, $mode) {}

/**
 * @param int<1, 64> $signal
 * @param callable(int, mixed): mixed|0|1 $handler
 */
function pcntl_signal($signal, $handler, $restart_syscalls) {}

/** @param int<1, 64> $signal */
function pcntl_signal_get_handler($signal) {}

/**
 * @param 0|1|2 $mode
 * @param non-empty-array<int<1, 64>> $signals
 * @throws \ValueError
 * @throws \TypeError
 */
function pcntl_sigprocmask($mode, $signals, $old_signals) {}

/** @throws \ErrorException */
function pcntl_wait($status, $flags, $resource_usage) {}

/** @throws \ErrorException */
function pcntl_waitpid($process_id, $status, $flags, $resource_usage) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \Error
 */
function pg_client_encoding(mixed $connection) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \Error
 */
function pg_clientencoding(mixed $connection) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \Error
 */
function pg_close(mixed $connection) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \Error
 */
function pg_dbname(mixed $connection) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \Error
 */
function pg_end_copy(mixed $connection) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \Error
 */
function pg_errormessage(mixed $connection) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \TypeError
 * @throws \Error
 * @throws \ArgumentCountError
 */
function pg_escape_bytea(mixed $connection, $string) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \TypeError
 * @throws \Error
 * @throws \ArgumentCountError
 */
function pg_escape_identifier(mixed $connection, $string) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \TypeError
 * @throws \Error
 * @throws \ArgumentCountError
 */
function pg_escape_literal(mixed $connection, $string) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \TypeError
 * @throws \Error
 * @throws \ArgumentCountError
 */
function pg_escape_string(mixed $connection, $string) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \TypeError
 * @throws \Error
 * @throws \ArgumentCountError
 */
function pg_exec(mixed $connection, $query) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \TypeError
 * @throws \Error
 * @throws \ArgumentCountError
 */
function pg_execute(mixed $connection, $statement_name, $params) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \Error
 */
function pg_host(mixed $connection) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \Error
 */
function pg_jit(mixed $connection) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \Error
 */
function pg_last_error(mixed $connection) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \TypeError
 * @throws \Error
 * @throws \ArgumentCountError
 */
function pg_lo_create(mixed $connection, $oid) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \TypeError
 * @throws \Error
 * @throws \ArgumentCountError
 */
function pg_lo_export(mixed $connection, $oid, $filename) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \TypeError
 * @throws \Error
 * @throws \ArgumentCountError
 */
function pg_lo_import(mixed $connection, $filename, $oid) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \TypeError
 * @throws \Error
 * @throws \ArgumentCountError
 */
function pg_locreate(mixed $connection, $oid) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \TypeError
 * @throws \Error
 * @throws \ArgumentCountError
 */
function pg_loexport(mixed $connection, $oid, $filename) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \TypeError
 * @throws \Error
 * @throws \ArgumentCountError
 */
function pg_loimport(mixed $connection, $filename, $oid) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \Error
 */
function pg_options(mixed $connection) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \TypeError
 * @throws \Error
 * @throws \ArgumentCountError
 */
function pg_parameter_status(mixed $connection, $name) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \Error
 */
function pg_ping(mixed $connection) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \Error
 */
function pg_port(mixed $connection) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \TypeError
 * @throws \Error
 * @throws \ArgumentCountError
 */
function pg_prepare(mixed $connection, $statement_name, $query) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \TypeError
 * @throws \Error
 * @throws \ArgumentCountError
 */
function pg_put_line(mixed $connection, $query) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \TypeError
 * @throws \Error
 * @throws \ArgumentCountError
 */
function pg_query(mixed $connection, $query) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \TypeError
 * @throws \Error
 * @throws \ArgumentCountError
 */
function pg_query_params(mixed $connection, $query, $params) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \TypeError
 * @throws \Error
 * @throws \ArgumentCountError
 */
function pg_set_client_encoding(mixed $connection, $encoding) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \TypeError
 * @throws \Error
 * @throws \ArgumentCountError
 */
function pg_set_error_verbosity(mixed $connection, $verbosity) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \TypeError
 * @throws \Error
 * @throws \ArgumentCountError
 */
function pg_setclientencoding(mixed $connection, $encoding) {}

/** @throws \Error */
function pg_trace($filename, $mode, $connection, $trace_mode) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \Error
 */
function pg_tty(mixed $connection) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \Error
 */
function pg_untrace(mixed $connection) {}

/**
 * @param \PgSql\Connection $connection
 * @throws \Error
 */
function pg_version(mixed $connection) {}

/** @param non-empty-string $filename */
function php_strip_whitespace($filename) {}

/** @param 'a'|'m'|'n'|'r'|'s'|'v' $mode */
function php_uname($mode) {}

/** @param non-empty-string $filename */
function posix_access($filename, $flags) {}

/** @param non-empty-string $filename */
function posix_eaccess($filename, $flags) {}

/** @param int<0, 2147483647> $process_id */
function posix_getsid($process_id) {}

/** @throws \ValueError */
function posix_mknod($filename, $flags, $major, $minor) {}

/**
 * @param int<0, 2147483647> $process_id
 * @param int<0, 2147483647> $process_group_id
 */
function posix_setpgid($process_id, $process_group_id) {}

/** @throws \ValueError */
function posix_setrlimit($resource, $soft_limit, $hard_limit) {}

/** @param 0|256|512|768 $flags */
function preg_match($pattern, $subject, $matches, $flags, $offset) {}

/** @param 0|1|2|256|257|258|512|513|514|768|769|770 $flags */
function preg_match_all($pattern, $subject, $matches, $flags, $offset) {}

/** @param array<string, callable(array<mixed>): string> $pattern */
function preg_replace_callback_array($pattern, $subject, $limit, &$count, $flags) {}

/** @throws \TypeError */
function proc_close($process) {}

/** @throws \TypeError */
function proc_get_status($process) {}

/** @throws \TypeError */
function proc_terminate($process, $signal) {}

/** @param int<1, max> $length */
function random_bytes($length) {}

/** @throws \TypeError */
function readdir($dir_handle) {}

/** @param non-empty-string $filename */
function readfile($filename, $use_include_path, $context) {}

/** @param non-empty-string $filename */
function readgzfile($filename, $use_include_path) {}

/**
 * @param callable(string|null): mixed $callback
 * @throws \ErrorException
 */
function readline_callback_handler_install($prompt, $callback) {}

/**
 * @param callable(string, int, int): mixed $callback
 * @throws \ErrorException
 */
function readline_completion_function($callback) {}

/** @throws \ValueError */
function request_parse_body($options) {}

/** @throws \TypeError */
function rewinddir($dir_handle) {}

/** @param non-empty-string $directory */
function scandir($directory, $sorting_order, $context) {}

/** @param int<0, max>|non-empty-array $lifetime_or_options */
function session_set_cookie_params($lifetime_or_options, $path, $domain, $secure, $httponly) {}

/**
 * @param \SessionHandlerInterface|callable(string, string): bool $open
 * @param bool|callable(): bool $close
 * @param callable(string): mixed $read
 * @param callable(string, string): mixed $write
 * @param callable(string): mixed $destroy
 * @param callable(int): mixed $gc
 * @param callable(): mixed|null $create_sid
 * @param callable(string): mixed|null $validate_sid
 * @param callable(string, string): mixed|null $update_timestamp
 * @throws \TypeError
 */
function session_set_save_handler($open, $close, $read, $write, $destroy, $gc, $create_sid, $validate_sid, $update_timestamp) {}

/**
 * @param array<non-empty-string, string|int|bool> $options
 * @throws \TypeError
 * @throws \ValueError
 */
function session_start($options) {}

/** @param non-empty-string $name */
function setcookie($name, $value, $expires_or_options, $path, $domain, $secure, $httponly) {}

/** @throws \ValueError */
function setrawcookie($name, $value, $expires_or_options, $path, $domain, $secure, $httponly) {}

/** @param 'bool'|'boolean'|'int'|'integer'|'float'|'double'|'string'|'array'|'object'|'null' $type */
function settype($var, $type) {}

/** @param non-empty-string $filename */
function sha1_file($filename, $binary) {}

/** @param int<min, 2147483647> $depth */
function simdjson_decode($json, $associative, $depth) {}

/** @param int<min, 2147483647> $depth */
function simdjson_is_valid($json, $depth) {}

/** @param int<min, 2147483647> $depth */
function simdjson_key_count($json, $key, $depth, $throw_if_uncountable) {}

/** @param int<min, 2147483647> $depth */
function simdjson_key_exists($json, $key, $depth) {}

/** @param int<min, 2147483647> $depth */
function simdjson_key_value($json, $key, $associative, $depth) {}

/**
 * @param class-string<\SimpleXMLElement>|null $class_name
 * @throws \TypeError
 */
function simplexml_load_file($filename, $class_name, $options, $namespace_or_prefix, $is_prefix) {}

/**
 * @param class-string<\SimpleXMLElement>|null $class_name
 * @throws \TypeError
 */
function simplexml_load_string($data, $class_name, $options, $namespace_or_prefix, $is_prefix) {}

/** @param 0|1 $mode */
function sizeof($value, $mode) {}

/** @param int<1, 6> $format */
function snmp_set_oid_numeric_print($format) {}

/** @param int<1, 6> $format */
function snmp_set_oid_output_format($format) {}

/** @param 0|1|2 $method */
function snmp_set_valueretrieval($method) {}

/** @param int<0, 65535> $port */
function socket_bind($socket, $address, $port) {}

/** @throws \ValueError */
function socket_cmsg_space($level, $type, $num) {}

/** @param int<0, 65535> $port */
function socket_create_listen($port, $backlog) {}

/**
 * @param 1|2|10 $domain
 * @param int<1, 5>|int<2049, 2053>|int<524289, 524293>|int<526337, 526341> $type
 * @throws \ErrorException
 * @throws \ValueError
 */
function socket_create_pair($domain, $type, $protocol, $pair) {}

/** @param int<-2147483648, 2147483647> $flags */
function socket_recvmsg($socket, $message, $flags) {}

/** @throws \ValueError */
function socket_select($read, $write, $except, $seconds, $microseconds) {}

/** @param int<0, max> $length */
function socket_send($socket, $data, $length, $flags) {}

/** @param int<-2147483648, 2147483647> $flags */
function socket_sendmsg($socket, $message, $flags) {}

/**
 * @param int<0, max> $length
 * @param int<0, 65535>|null $port
 */
function socket_sendto($socket, $data, $length, $flags, $address, $port) {}

/** @param 0|1|2 $mode */
function socket_shutdown($socket, $mode) {}

/** @param int<-2147483648, 2147483647> $error_code */
function socket_strerror($error_code) {}

/** @param int<0, max>|null $length */
function socket_write($socket, $data, $length) {}

/**
 * @param non-empty-string $password
 * @throws \ErrorException
 */
function sodium_crypto_pwhash($length, $password, $salt, $opslimit, $memlimit, $algo) {}

/**
 * @param non-empty-string $password
 * @throws \ErrorException
 */
function sodium_crypto_pwhash_scryptsalsa208sha256($length, $password, $salt, $opslimit, $memlimit) {}

/**
 * @param non-empty-string $password
 * @throws \ErrorException
 */
function sodium_crypto_pwhash_scryptsalsa208sha256_str($password, $opslimit, $memlimit) {}

/** @throws \ErrorException */
function sodium_crypto_pwhash_scryptsalsa208sha256_str_verify($hash, $password) {}

/**
 * @param non-empty-string $password
 * @throws \ErrorException
 */
function sodium_crypto_pwhash_str($password, $opslimit, $memlimit) {}

/**
 * @param non-empty-string $password
 * @throws \ErrorException
 */
function sodium_crypto_pwhash_str_verify($hash, $password) {}

/** @throws \TypeError */
function sqlsrv_begin_transaction($conn) {}

/** @throws \TypeError */
function sqlsrv_cancel($stmt) {}

/** @throws \TypeError */
function sqlsrv_client_info($conn) {}

/** @throws \TypeError */
function sqlsrv_close($conn) {}

/** @throws \TypeError */
function sqlsrv_commit($conn) {}

/** @throws \TypeError */
function sqlsrv_execute($stmt) {}

/** @throws \TypeError */
function sqlsrv_fetch($stmt, $row, $offset) {}

/** @throws \TypeError */
function sqlsrv_fetch_array($stmt, $fetch_type, $row, $offset) {}

/** @throws \TypeError */
function sqlsrv_fetch_object($stmt, $class_name, $ctor_params, $row, $offset) {}

/** @throws \TypeError */
function sqlsrv_field_metadata($stmt) {}

/** @throws \TypeError */
function sqlsrv_free_stmt($stmt) {}

/** @throws \TypeError */
function sqlsrv_has_rows($stmt) {}

/** @throws \TypeError */
function sqlsrv_next_result($stmt) {}

/** @throws \TypeError */
function sqlsrv_num_fields($stmt) {}

/** @throws \TypeError */
function sqlsrv_num_rows($stmt) {}

/** @throws \TypeError */
function sqlsrv_rollback($conn) {}

/** @throws \TypeError */
function sqlsrv_rows_affected($stmt) {}

/** @throws \TypeError */
function sqlsrv_send_stream_data($stmt) {}

/** @throws \TypeError */
function sqlsrv_server_info($stmt) {}

/** @throws \TypeError */
function ssh2_fingerprint($session, $flags) {}

/** @throws \TypeError */
function ssh2_forward_accept($listener, $host, $port) {}

/** @throws \TypeError */
function ssh2_hostkey($session) {}

/** @throws \TypeError */
function ssh2_keepalive_config($session, $want_reply, $interval) {}

/** @throws \TypeError */
function ssh2_keepalive_send($session) {}

/** @throws \TypeError */
function ssh2_methods_negotiated($session) {}

/** @throws \TypeError */
function ssh2_publickey_init($session) {}

/** @throws \TypeError */
function ssh2_publickey_list($pkey) {}

/** @throws \TypeError */
function ssh2_send_signal($channel, $signal) {}

/** @throws \TypeError */
function ssh2_set_timeout($session, $seconds, $microseconds) {}

/** @throws \TypeError */
function ssh2_sftp($session) {}

/** @throws \TypeError */
function ssh2_shell($session, $termtype, $env, $width, $height, $width_height_type) {}

/** @throws \TypeError */
function ssh2_shell_resize($session, $width, $height) {}

/** @param non-empty-string $string */
function str_decrement($string) {}

/**
 * @param non-empty-string $separator
 * @param non-empty-string $enclosure
 */
function str_getcsv($string, $separator, $enclosure, $escape) {}

/** @param non-empty-string $string */
function str_increment($string) {}

/** @param int<0, max> $times */
function str_repeat($string, $times) {}

/** @param int<1, max> $length */
function str_split($string, $length) {}

/** @param 0|1|2 $format */
function str_word_count($string, $format, $characters) {}

/** @throws \TypeError */
function stream_bucket_make_writeable($brigade) {}

/** @param array<string, array<string, mixed>>|null $options */
function stream_context_create($options, $params) {}

/** @param array<string, array<string, mixed>>|null $options */
function stream_context_get_default($options) {}

/** @param array<string, array<string, mixed>> $options */
function stream_context_set_default($options) {}

/**
 * @param resource $context
 * @throws \TypeError
 */
function stream_context_set_option($context, $wrapper_or_options, $option_name, $value) {}

/**
 * @param non-empty-string $filter_name
 * @param non-empty-string $class
 */
function stream_filter_register($filter_name, $class) {}

/** @throws \TypeError */
function stream_filter_remove($stream_filter) {}

/** @param int<-1, max>|null $length */
function stream_get_contents($stream, $length, $offset) {}

/** @param int<0, max> $length */
function stream_get_line($stream, $length, $ending) {}

/**
 * @param class-string $class
 * @throws \TypeError
 */
function stream_register_wrapper($protocol, $class, $flags) {}

/** @throws \ValueError */
function stream_select($read, $write, $except, $seconds, $microseconds) {}

/** @param int<1, max> $size */
function stream_set_chunk_size($stream, $size) {}

/** @param int<1, max> $length */
function stream_socket_recvfrom($socket, $length, $flags, $address) {}

/** @param 0|1|2 $mode */
function stream_socket_shutdown($stream, $mode) {}

/**
 * @param class-string $class
 * @throws \TypeError
 */
function stream_wrapper_register($protocol, $class, $flags) {}

/** @param int<0, max> $length */
function strncasecmp($string1, $string2, $length) {}

/** @param int<0, max> $length */
function strncmp($string1, $string2, $length) {}

/** @param non-empty-string $characters */
function strpbrk($string, $characters) {}

/** @param int<0, max>|null $length */
function substr_compare($haystack, $needle, $offset, $length, $case_insensitive) {}

/** @param non-empty-string $needle */
function substr_count($haystack, $needle, $offset, $length) {}

/** @param non-falsy-string|null $domain */
function textdomain($domain) {}

/** @throws \Error */
function tidy_get_html_ver($tidy) {}

/** @throws \ValueError */
function tidy_get_opt_doc($tidy, $option) {}

/** @throws \ValueError */
function tidy_getopt($tidy, $option) {}

/** @throws \Error */
function tidy_is_xhtml($tidy) {}

/** @throws \Error */
function tidy_is_xml($tidy) {}

/**
 * @param non-empty-string $filename
 * @param array{}|string|null $config
 * @throws \ValueError
 * @throws \TypeError
 * @throws \Error
 */
function tidy_parse_file($filename, $config, $encoding, $useIncludePath) {}

/**
 * @param array{}|string|null $config
 * @throws \ValueError
 * @throws \TypeError
 * @throws \Error
 */
function tidy_parse_string($string, $config, $encoding) {}

/**
 * @param non-empty-string $filename
 * @param array{}|string|null $config
 * @throws \ValueError
 * @throws \TypeError
 * @throws \Error
 */
function tidy_repair_file($filename, $config, $encoding, $useIncludePath) {}

/**
 * @param array{}|string|null $config
 * @throws \ValueError
 * @throws \TypeError
 * @throws \Error
 */
function tidy_repair_string($string, $config, $encoding) {}

/** @param int $mtime */
function touch($filename, $mtime, $atime) {}

/** @param 0|1 $direction */
function transliterator_create($id, $direction) {}

/** @param 0|1 $direction */
function transliterator_create_from_rules($rules, $direction) {}

/** @param 256|512|1024|16384 $error_level */
function trigger_error($message, $error_level) {}

/** @param int<0, max>|null $timestamp */
function unixtojd($timestamp) {}

/** @param 256|512|1024|16384 $error_level */
function user_error($message, $error_level) {}

/** @throws \ValueError */
function uuid_compare($uuid1, $uuid2) {}

/** @param 0|1|4 $uuid_type */
function uuid_create($uuid_type) {}

/** @throws \ValueError */
function uuid_generate_md5($uuid_ns, $name) {}

/** @throws \ValueError */
function uuid_generate_sha1($uuid_ns, $name) {}

/** @throws \ValueError */
function uuid_is_null($uuid) {}

/** @throws \ValueError */
function uuid_mac($uuid) {}

/** @throws \ValueError */
function uuid_parse($uuid) {}

/** @throws \ValueError */
function uuid_time($uuid) {}

/** @throws \ValueError */
function uuid_type($uuid) {}

/** @throws \ValueError */
function uuid_unparse($uuid) {}

/** @throws \ValueError */
function uuid_variant($uuid) {}

/** @param non-empty-string $break */
function wordwrap($string, $width, $break, $cut_long_words) {}

/** @throws \ErrorException */
function xdebug_call_class($depth) {}

/** @throws \ErrorException */
function xdebug_call_file($depth) {}

/** @throws \ErrorException */
function xdebug_call_function($depth) {}

/** @throws \ErrorException */
function xdebug_call_line($depth) {}

/** @throws \ErrorException */
function xdebug_get_collected_errors($emptyList) {}

/** @throws \ErrorException */
function xdebug_get_function_stack($options) {}

/** @throws \ErrorException */
function xdebug_get_monitored_functions() {}

/** @throws \ErrorException */
function xdebug_get_stack_depth() {}

/** @throws \ErrorException */
function xdebug_print_function_stack($message, $options) {}

/** @throws \ErrorException */
function xdebug_start_gcstats($gcstatsFile) {}

/** @throws \ErrorException */
function xdebug_start_trace($traceFile, $options) {}

/** @throws \ErrorException */
function xdebug_stop_gcstats() {}

/** @throws \ErrorException */
function xdebug_stop_trace() {}

/** @throws \ErrorException */
function xdebug_time_index() {}

/** @param 'UTF-8'|'ISO-8859-1'|'US-ASCII'|null $encoding */
function xml_parser_create($encoding) {}

/** @param 'UTF-8'|'ISO-8859-1'|'US-ASCII'|null $encoding */
function xml_parser_create_ns($encoding, $separator) {}

/**
 * @param callable(\XMLParser, string): mixed|string|null $handler
 * @throws \ErrorException
 */
function xml_set_character_data_handler($parser, $handler) {}

/**
 * @param callable(\XMLParser, string): mixed|string|null $handler
 * @throws \ErrorException
 */
function xml_set_default_handler($parser, $handler) {}

/**
 * @param callable(\XMLParser, string, array<string, string>): mixed|string|null $start_handler
 * @param callable(\XMLParser, string): mixed|string|null $end_handler
 * @throws \ErrorException
 */
function xml_set_element_handler($parser, $start_handler, $end_handler) {}

/**
 * @param callable(\XMLParser, string|false): mixed|string|null $handler
 * @throws \ErrorException
 */
function xml_set_end_namespace_decl_handler($parser, $handler) {}

/**
 * @param callable(\XMLParser, string, string|false, string|false, string|false): mixed|string|null $handler
 * @throws \ErrorException
 */
function xml_set_external_entity_ref_handler($parser, $handler) {}

/**
 * @param callable(\XMLParser, string, string|false, string|false, string|false): mixed|string|null $handler
 * @throws \ErrorException
 */
function xml_set_notation_decl_handler($parser, $handler) {}

/**
 * @param callable(\XMLParser, string, string): mixed|string|null $handler
 * @throws \ErrorException
 */
function xml_set_processing_instruction_handler($parser, $handler) {}

/**
 * @param callable(\XMLParser, string|false, string): mixed|string|null $handler
 * @throws \ErrorException
 */
function xml_set_start_namespace_decl_handler($parser, $handler) {}

/**
 * @param callable(\XMLParser, string, string|false, string|false, string|false, string): mixed|string|null $handler
 * @throws \ErrorException
 */
function xml_set_unparsed_entity_decl_handler($parser, $handler) {}

/** @param non-empty-string $uri */
function xmlwriter_open_uri($uri) {}

/**
 * @param scalar|null|array<mixed>|object $data
 * @throws \ErrorException
 */
function yaml_emit($data, $encoding, $linebreak, $callbacks) {}

/** @param non-empty-string $filename */
function yaml_emit_file($filename, $data, $encoding, $linebreak, $callbacks) {}

/** @param non-empty-string $filename */
function yaml_parse_file($filename, $pos, $ndocs, $callbacks) {}

/** @param non-empty-string $url */
function yaml_parse_url($url, $pos, $ndocs, $callbacks) {}

/** @throws \TypeError */
function zip_entry_close($zip_entry) {}

/** @throws \TypeError */
function zip_entry_compressedsize($zip_entry) {}

/** @throws \TypeError */
function zip_entry_compressionmethod($zip_entry) {}

/** @throws \TypeError */
function zip_entry_filesize($zip_entry) {}

/** @throws \TypeError */
function zip_entry_name($zip_entry) {}

/** @throws \TypeError */
function zip_entry_read($zip_entry, $len) {}

/** @param non-empty-string $filename */
function zip_open($filename) {}

/** @throws \TypeError */
function zip_read($zip) {}

/** @param int<0, max> $max_length */
function zlib_decode($data, $max_length) {}

/**
 * @param -15|15|31 $encoding
 * @param int<-1, 9> $level
 */
function zlib_encode($data, $encoding, $level) {}

/** @throws \ErrorException */
function zstd_decompress($data, $dict) {}

/** @throws \ErrorException */
function zstd_uncompress($data, $dict) {}

class DOMDocument
{
    /** @param non-empty-string $source */
    public function loadHTML($source, $options) {}

    /** @param non-empty-string $source */
    public function loadXML($source, $options) {}

    /** @param non-empty-string $source */
    public function relaxNGValidateSource($source) {}

    /** @param non-empty-string $source */
    public function schemaValidateSource($source, $flags) {}

    /** @param non-empty-string $filename */
    public function load($filename, $options) {}

    /** @param non-empty-string $filename */
    public function loadHTMLFile($filename, $options) {}

    /** @param non-empty-string $filename */
    public function save($filename, $options) {}

    /** @param non-empty-string $filename */
    public function saveHTMLFile($filename) {}

    /**
     * @param class-string<\DOMNode> $baseClass
     * @throws \TypeError
     * @throws \Error
     */
    public function registerNodeClass($baseClass, $extendedClass) {}

    /** @param non-empty-string $filename */
    public function relaxNGValidate($filename) {}

    /** @param non-empty-string $filename */
    public function schemaValidate($filename, $flags) {}
}

class DOMImplementation
{
    /** @param non-empty-string $qualifiedName */
    public function createDocumentType($qualifiedName, $publicId, $systemId) {}
}

class DOMNamedNodeMap
{
    /** @param int<0, 2147483647> $index */
    public function item($index) {}
}

class DOMText
{
    /** @param int<0, max> $offset */
    public function splitText($offset) {}
}

class FFI
{
    /** @param int<0, max> $size */
    public function memcmp($ptr1, $ptr2, $size) {}

    /** @throws \Error */
    public function __construct() {}
}

class GMP
{
    /** @param decimal-int-string|int $num */
    public function __construct($num, $base) {}
}

class IntlBreakIterator
{
    /** @param int<-2147483648, 2147483647> $offset */
    public function following($offset) {}

    /** @param 0|1|2 $type */
    public function getPartsIterator($type) {}

    /** @param int<-2147483648, 2147483647> $offset */
    public function isBoundary($offset) {}

    /** @param int<-2147483648, 2147483647>|null $offset */
    public function next($offset) {}

    /** @param int<-2147483648, 2147483647> $offset */
    public function preceding($offset) {}
}

class IntlCalendar
{
    /**
     * @param int<0, 23> $field
     * @param int<-2147483648, 2147483647> $value
     */
    public function add($field, $value) {}

    /** @param int<0, 23>|null $field */
    public function clear($field) {}

    /** @param int<0, 23> $field */
    public function fieldDifference($timestamp, $field) {}

    /** @param int<0, 23> $field */
    public function get($field) {}

    /** @param int<0, 23> $field */
    public function getActualMaximum($field) {}

    /** @param int<0, 23> $field */
    public function getActualMinimum($field) {}

    /** @param int<1, 7> $dayOfWeek */
    public function getDayOfWeekType($dayOfWeek) {}

    /** @param int<0, 23> $field */
    public function getGreatestMinimum($field) {}

    /** @param int<0, 23> $field */
    public function getLeastMaximum($field) {}

    /** @param 0|1 $type */
    public function getLocale($type) {}

    /** @param int<0, 23> $field */
    public function getMaximum($field) {}

    /** @param int<0, 23> $field */
    public function getMinimum($field) {}

    /** @param int<1, 7> $dayOfWeek */
    public function getWeekendTransition($dayOfWeek) {}

    /** @param int<0, 23> $field */
    public function isSet($field) {}

    /**
     * @param int<0, 23> $field
     * @param bool|int<-2147483648, 2147483647> $value
     */
    public function roll($field, $value) {}

    /**
     * @param int<0, 23> $year
     * @param int<-2147483648, 2147483647> $month
     * @param int<-2147483648, 2147483647> $dayOfMonth
     * @param int<-2147483648, 2147483647> $hour
     * @param int<-2147483648, 2147483647> $minute
     * @param int<-2147483648, 2147483647> $second
     */
    public function set($year, $month, $dayOfMonth, $hour, $minute, $second) {}

    /**
     * @param int<-2147483648, 2147483647> $year
     * @param int<-2147483648, 2147483647> $month
     * @param int<-2147483648, 2147483647> $dayOfMonth
     */
    public function setDate($year, $month, $dayOfMonth) {}

    /**
     * @param int<-2147483648, 2147483647> $year
     * @param int<-2147483648, 2147483647> $month
     * @param int<-2147483648, 2147483647> $dayOfMonth
     * @param int<-2147483648, 2147483647> $hour
     * @param int<-2147483648, 2147483647> $minute
     * @param int<-2147483648, 2147483647>|null $second
     */
    public function setDateTime($year, $month, $dayOfMonth, $hour, $minute, $second) {}

    /** @param int<1, 7> $dayOfWeek */
    public function setFirstDayOfWeek($dayOfWeek) {}

    /** @param int<1, 7> $days */
    public function setMinimalDaysInFirstWeek($days) {}

    /** @param 0|1 $option */
    public function setRepeatedWallTimeOption($option) {}

    /** @param 0|1|2 $option */
    public function setSkippedWallTimeOption($option) {}
}

class IntlGregorianCalendar
{
    /**
     * @param int<-2147483648, 2147483647> $year
     * @param int<-2147483648, 2147483647> $month
     * @param int<-2147483648, 2147483647> $dayOfMonth
     */
    public function createFromDate($year, $month, $dayOfMonth) {}

    /**
     * @param int<-2147483648, 2147483647> $year
     * @param int<-2147483648, 2147483647> $month
     * @param int<-2147483648, 2147483647> $dayOfMonth
     * @param int<-2147483648, 2147483647> $hour
     * @param int<-2147483648, 2147483647> $minute
     * @param int<-2147483648, 2147483647>|null $second
     */
    public function createFromDateTime($year, $month, $dayOfMonth, $hour, $minute, $second) {}

    /** @param int<-2147483648, 2147483647> $year */
    public function isLeapYear($year) {}

    /**
     * @throws \TypeError
     * @throws \ValueError
     */
    public function __construct($timezoneOrYear, $localeOrMonth, $day, $hour, $minute, $second) {}
}

class IntlTimeZone
{
    /** @param string|int<-2147483648, 2147483647>|null $countryOrRawOffset */
    public function createEnumeration($countryOrRawOffset) {}

    /**
     * @param 0|1|2 $type
     * @param int<-2147483648, 2147483647>|null $rawOffset
     */
    public function createTimeZoneIDEnumeration($type, $region, $rawOffset) {}

    /** @param int<-2147483648, 2147483647> $offset */
    public function getEquivalentID($timezoneId, $offset) {}
}

class Normalizer
{
    /** @param 4|8|16|32|48 $form */
    public function isNormalized($string, $form) {}

    /** @param 4|8|16|32|48 $form */
    public function normalize($string, $form) {}
}

class NumberFormatter
{
    /** @param 0|1|2|3 $type */
    public function format($num, $type) {}

    /** @param 1|2|3 $type */
    public function parse($string, $type, $offset) {}

    /**
     * @param int $value
     * @throws \ErrorException
     */
    public function setAttribute($attribute, $value) {}
}

class SoapHeader
{
    /**
     * @param non-empty-string $namespace
     * @param non-empty-string $name
     * @param string|1|2|3|null $actor
     */
    public function __construct($namespace, $name, $data, $mustUnderstand, $actor) {}
}

class SoapParam
{
    /** @param non-empty-string $name */
    public function __construct($data, $name) {}
}

class SplFileObject
{
    /** @throws \ValueError */
    public function fgetcsv($separator, $enclosure, $escape) {}

    /** @param 1|2|3 $operation */
    public function flock($operation, $wouldBlock) {}

    /**
     * @param array<scalar|null> $fields
     * @throws \ValueError
     * @throws \ErrorException
     * @throws \Error
     */
    public function fputcsv($fields, $separator, $enclosure, $escape, $eol) {}

    /** @param int<1, max> $length */
    public function fread($length) {}

    /** @param int<0, max> $size */
    public function ftruncate($size) {}

    /** @param int<0, max> $line */
    public function seek($line) {}

    /** @param int<0, max> $maxLength */
    public function setMaxLineLen($maxLength) {}

    /** @throws \ValueError */
    public function fscanf($format, ...$vars) {}

    /** @param non-empty-string $filename */
    public function __construct($filename, $mode, $useIncludePath, $context) {}
}

class SplFixedArray
{
    /** @param int<0, max> $size */
    public function __construct($size) {}

    /** @param int<0, max> $size */
    public function setSize($size) {}
}

class Transliterator
{
    /** @param 0|1 $direction */
    public function create($id, $direction) {}

    /** @param 0|1 $direction */
    public function createFromRules($rules, $direction) {}
}

class XMLReader
{
    /** @param non-empty-string $source */
    public function XML($source, $encoding, $flags) {}

    /** @param non-empty-string $source */
    public function fromString($source, $encoding, $flags) {}

    /** @param non-empty-string $uri */
    public function fromUri($uri, $encoding, $flags) {}

    /** @param non-empty-string $name */
    public function getAttribute($name) {}

    /**
     * @param non-empty-string $name
     * @param non-empty-string $namespace
     */
    public function getAttributeNs($name, $namespace) {}

    /** @param non-empty-string $prefix */
    public function lookupNamespace($prefix) {}

    /** @param non-empty-string $name */
    public function moveToAttribute($name) {}

    /**
     * @param non-empty-string $name
     * @param non-empty-string $namespace
     */
    public function moveToAttributeNs($name, $namespace) {}

    /** @param non-empty-string $uri */
    public function open($uri, $encoding, $flags) {}

    /** @throws \Error */
    public function setRelaxNGSchemaSource($source) {}

    /** @throws \Error */
    public function expand($baseNode) {}

    /** @throws \Error */
    public function getParserProperty($property) {}

    /** @throws \Error */
    public function next($name) {}

    /** @throws \Error */
    public function read() {}

    /** @throws \Error */
    public function setParserProperty($property, $value) {}

    /** @throws \Error */
    public function setRelaxNGSchema($filename) {}

    /** @throws \Error */
    public function setSchema($filename) {}
}

class XMLWriter
{
    /** @param non-empty-string $uri */
    public function openUri($uri) {}

    /** @throws \Error */
    public function toUri($uri) {}

    /** @throws \Error */
    public function endAttribute() {}

    /** @throws \Error */
    public function endCdata() {}

    /** @throws \Error */
    public function endComment() {}

    /** @throws \Error */
    public function endDocument() {}

    /** @throws \Error */
    public function endDtd() {}

    /** @throws \Error */
    public function endDtdAttlist() {}

    /** @throws \Error */
    public function endDtdElement() {}

    /** @throws \Error */
    public function endDtdEntity() {}

    /** @throws \Error */
    public function endElement() {}

    /** @throws \Error */
    public function endPi() {}

    /** @throws \Error */
    public function flush($empty) {}

    /** @throws \Error */
    public function fullEndElement() {}

    /** @throws \Error */
    public function openMemory() {}

    /** @throws \Error */
    public function outputMemory($flush) {}

    /** @throws \Error */
    public function setIndent($enable) {}

    /** @throws \Error */
    public function setIndentString($indentation) {}

    /** @throws \Error */
    public function startAttribute($name) {}

    /** @throws \Error */
    public function startAttributeNs($prefix, $name, $namespace) {}

    /** @throws \Error */
    public function startCdata() {}

    /** @throws \Error */
    public function startComment() {}

    /** @throws \Error */
    public function startDocument($version, $encoding, $standalone) {}

    /** @throws \Error */
    public function startDtd($qualifiedName, $publicId, $systemId) {}

    /** @throws \Error */
    public function startDtdAttlist($name) {}

    /** @throws \Error */
    public function startDtdElement($qualifiedName) {}

    /** @throws \Error */
    public function startDtdEntity($name, $isParam) {}

    /** @throws \Error */
    public function startElement($name) {}

    /** @throws \Error */
    public function startElementNs($prefix, $name, $namespace) {}

    /** @throws \Error */
    public function startPi($target) {}

    /** @throws \Error */
    public function text($content) {}

    /** @throws \Error */
    public function writeAttribute($name, $value) {}

    /** @throws \Error */
    public function writeAttributeNs($prefix, $name, $namespace, $value) {}

    /** @throws \Error */
    public function writeCdata($content) {}

    /** @throws \Error */
    public function writeComment($content) {}

    /** @throws \Error */
    public function writeDtd($name, $publicId, $systemId, $content) {}

    /** @throws \Error */
    public function writeDtdAttlist($name, $content) {}

    /** @throws \Error */
    public function writeDtdElement($name, $content) {}

    /** @throws \Error */
    public function writeDtdEntity($name, $content, $isParam, $publicId, $systemId, $notationData) {}

    /** @throws \Error */
    public function writeElement($name, $content) {}

    /** @throws \Error */
    public function writeElementNs($prefix, $name, $namespace, $content) {}

    /** @throws \Error */
    public function writePi($target, $content) {}

    /** @throws \Error */
    public function writeRaw($content) {}
}

class ZipArchive
{
    /** @throws \ValueError */
    public function addFile($filepath, $entryname, $start, $length, $flags) {}

    /** @throws \ValueError */
    public function getCommentName($name, $flags) {}

    /** @throws \ValueError */
    public function getExternalAttributesName($name, $opsys, $attr, $flags) {}

    /** @throws \ValueError */
    public function getFromName($name, $len, $flags) {}

    /** @throws \ValueError */
    public function getStream($name) {}

    /** @throws \ValueError */
    public function getStreamName($name, $flags) {}

    /** @throws \ValueError */
    public function renameIndex($index, $new_name) {}

    /** @throws \ValueError */
    public function renameName($name, $new_name) {}

    /** @throws \ValueError */
    public function replaceFile($filepath, $index, $start, $length, $flags) {}

    /** @throws \ValueError */
    public function setCommentName($name, $comment) {}

    /** @throws \ValueError */
    public function setCompressionName($name, $method, $compflags) {}

    /** @throws \ValueError */
    public function setEncryptionName($name, $method, $password) {}

    /** @throws \ValueError */
    public function setExternalAttributesName($name, $opsys, $attr, $flags) {}

    /** @throws \ValueError */
    public function setMtimeName($name, $timestamp, $flags) {}

    /** @throws \ValueError */
    public function statName($name, $flags) {}

    /** @throws \ValueError */
    public function addEmptyDir($dirname, $flags) {}

    /** @throws \ValueError */
    public function addFromString($name, $content, $flags) {}

    /** @throws \ValueError */
    public function addGlob($pattern, $flags, $options) {}

    /** @throws \ValueError */
    public function addPattern($pattern, $path, $options) {}

    /** @throws \ValueError */
    public function close() {}

    /** @throws \ValueError */
    public function count() {}

    /** @throws \ValueError */
    public function deleteIndex($index) {}

    /** @throws \ValueError */
    public function deleteName($name) {}

    /** @throws \ValueError */
    public function extractTo($pathto, $files) {}

    /** @throws \ValueError */
    public function getArchiveComment($flags) {}

    /** @throws \ValueError */
    public function getArchiveFlag($flag, $flags) {}

    /** @throws \ValueError */
    public function getCommentIndex($index, $flags) {}

    /** @throws \ValueError */
    public function getExternalAttributesIndex($index, $opsys, $attr, $flags) {}

    /** @throws \ValueError */
    public function getFromIndex($index, $len, $flags) {}

    /** @throws \ValueError */
    public function getNameIndex($index, $flags) {}

    /** @throws \ValueError */
    public function getStreamIndex($index, $flags) {}

    /** @throws \ValueError */
    public function locateName($name, $flags) {}

    /** @throws \ValueError */
    public function registerCancelCallback($callback) {}

    /** @throws \ValueError */
    public function registerProgressCallback($rate, $callback) {}

    /** @throws \ValueError */
    public function setArchiveComment($comment) {}

    /** @throws \ValueError */
    public function setArchiveFlag($flag, $value) {}

    /** @throws \ValueError */
    public function setCommentIndex($index, $comment) {}

    /** @throws \ValueError */
    public function setCompressionIndex($index, $method, $compflags) {}

    /** @throws \ValueError */
    public function setEncryptionIndex($index, $method, $password) {}

    /** @throws \ValueError */
    public function setExternalAttributesIndex($index, $opsys, $attr, $flags) {}

    /** @throws \ValueError */
    public function setMtimeIndex($index, $timestamp, $flags) {}

    /** @throws \ValueError */
    public function setPassword($password) {}

    /** @throws \ValueError */
    public function statIndex($index, $flags) {}

    /** @throws \ValueError */
    public function unchangeAll() {}

    /** @throws \ValueError */
    public function unchangeArchive() {}

    /** @throws \ValueError */
    public function unchangeIndex($index) {}

    /** @throws \ValueError */
    public function unchangeName($name) {}

    /** @param non-empty-string $filename */
    public function open($filename, $flags) {}
}

class DOMNode
{
    /**
     * @throws \Error
     * @throws \ValueError
     */
    public function C14N($exclusive, $withComments, $xpath, $nsPrefixes) {}

    /**
     * @throws \Error
     * @throws \ValueError
     */
    public function C14NFile($uri, $exclusive, $withComments, $xpath, $nsPrefixes) {}
}

class Directory
{
    /** @throws \Error */
    public function __construct() {}
}

class Generator
{
    /** @throws \Error */
    public function __construct() {}
}

class Iterator
{
    /** @throws \Error */
    public function current() {}

    /** @throws \Error */
    public function key() {}
}

class WeakReference
{
    /** @throws \Error */
    public function __construct() {}
}

class RedisBlessScanIterator
{
    /** @throws \Error */
    public function __construct() {}
}

class APCUIterator
{
    /** @throws \Error */
    public function __construct($search, $format, $chunk_size, $list) {}
}

class SessionHandler
{
    /** @throws \Error */
    public function close() {}

    /** @throws \Error */
    public function create_sid() {}

    /** @throws \Error */
    public function destroy($id) {}

    /** @throws \Error */
    public function gc($max_lifetime) {}

    /** @throws \Error */
    public function open($path, $name) {}

    /** @throws \Error */
    public function read($id) {}

    /** @throws \Error */
    public function write($id, $data) {}
}

class ArrayObject
{
    /** @throws \ErrorException */
    public function offsetGet($key) {}

    /**
     * @throws \ErrorException
     * @throws \Error
     */
    public function asort($flags) {}

    /**
     * @throws \ErrorException
     * @throws \Error
     */
    public function natsort() {}

    /**
     * @throws \ErrorException
     * @throws \Error
     */
    public function natcasesort() {}

    /**
     * @param class-string<\ArrayIterator> $iteratorClass
     * @throws \TypeError
     */
    public function __construct($array, $flags, $iteratorClass) {}
}

class ArrayIterator
{
    /** @throws \ErrorException */
    public function offsetGet($key) {}

    /**
     * @throws \ErrorException
     * @throws \Error
     */
    public function asort($flags) {}

    /**
     * @throws \ErrorException
     * @throws \Error
     */
    public function natsort() {}

    /**
     * @throws \ErrorException
     * @throws \Error
     */
    public function natcasesort() {}
}

class CallbackFilterIterator
{
    /** @param callable(mixed, mixed, \Iterator<mixed, mixed>): mixed $callback */
    public function __construct($callback) {}
}

class RecursiveCallbackFilterIterator
{
    /** @param callable(mixed, mixed, \RecursiveIterator<mixed, mixed>): mixed $callback */
    public function __construct($callback) {}
}

class Closure
{
    /** @throws \Error */
    public function getCurrent() {}
}

class Fiber
{
    /** @throws \FiberError */
    public function resume($value) {}

    /** @throws \FiberError */
    public function start(...$args) {}

    /** @throws \FiberError */
    public function suspend($value) {}

    /** @throws \FiberError */
    public function throw($exception) {}
}

class IntlDateFormatter
{
    /**
     * @param null $locale
     * @throws \ValueError
     */
    public function create($locale, $dateType, $timeType, $timezone, $calendar, $pattern) {}

    /** @throws \ErrorException */
    public function localtime($string, $offset) {}

    /** @throws \ErrorException */
    public function parse($string, $offset) {}
}

class IntlListFormatter
{
    /** @throws \ValueError */
    public function __construct($locale, $type, $width) {}
}

class Locale
{
    /**
     * @param array<string> $languageTag
     * @throws \TypeError
     */
    public function lookup($languageTag, $locale, $canonicalize, $defaultLocale) {}
}

class ReflectionClass
{
    /**
     * @param class-string|null $name
     * @param 0|2 $flags
     * @throws \ValueError
     * @throws \Error
     */
    public function getAttributes($name, $flags) {}

    /** @throws \TypeError */
    public function getLazyInitializer($object) {}

    /** @throws \TypeError */
    public function initializeLazyObject($object) {}

    /** @throws \TypeError */
    public function isUninitializedLazyObject($object) {}

    /** @throws \TypeError */
    public function markLazyObjectAsInitialized($object) {}

    /** @throws \Error */
    public function newLazyGhost($initializer, $options) {}

    /** @throws \Error */
    public function newLazyProxy($factory, $options) {}

    /** @throws \Error */
    public function newInstanceWithoutConstructor() {}

    /** @throws \Error */
    public function newInstance(...$args) {}

    /** @throws \Error */
    public function newInstanceArgs($args) {}

    /** @throws \Error */
    public function resetAsLazyGhost($object, $initializer, $options) {}

    /** @throws \Error */
    public function resetAsLazyProxy($object, $factory, $options) {}
}

class ReflectionFunctionAbstract
{
    /**
     * @param class-string|null $name
     * @param 0|2 $flags
     * @throws \ValueError
     * @throws \Error
     */
    public function getAttributes($name, $flags) {}
}

class ReflectionParameter
{
    /**
     * @param class-string|null $name
     * @param 0|2 $flags
     * @throws \ValueError
     * @throws \Error
     */
    public function getAttributes($name, $flags) {}
}

class ReflectionProperty
{
    /**
     * @param class-string|null $name
     * @param 0|2 $flags
     * @throws \ValueError
     * @throws \Error
     */
    public function getAttributes($name, $flags) {}

    /** @throws \TypeError */
    public function getValue($object) {}

    /** @throws \TypeError */
    public function isInitialized($object) {}

    /** @throws \TypeError */
    public function isLazy($object) {}
}

class ReflectionClassConstant
{
    /**
     * @param class-string|null $name
     * @param 0|2 $flags
     * @throws \ValueError
     * @throws \Error
     */
    public function getAttributes($name, $flags) {}
}

class ReflectionConstant
{
    /**
     * @param class-string|null $name
     * @param 0|2 $flags
     * @throws \ValueError
     * @throws \Error
     */
    public function getAttributes($name, $flags) {}
}

class SplFileInfo
{
    /**
     * @param class-string<\SplFileInfo>|null $class
     * @throws \TypeError
     */
    public function getFileInfo($class) {}

    /**
     * @param class-string<\SplFileInfo>|null $class
     * @throws \TypeError
     */
    public function getPathInfo($class) {}

    /** @throws \ValueError */
    public function openFile($mode, $useIncludePath, $context) {}
}

class WeakMap
{
    /** @throws \Error */
    public function offsetGet($object) {}
}

class EvLoop
{
    /** @throws \ArgumentCountError */
    public function check() {}

    /** @throws \ArgumentCountError */
    public function embed() {}

    /** @throws \ArgumentCountError */
    public function fork() {}

    /** @throws \ArgumentCountError */
    public function prepare() {}
}

class EventBuffer
{
    /** @param int<0, max> $max_bytes */
    public function copyout($data, $max_bytes) {}

    /** @param int<0, max> $max_bytes */
    public function read($max_bytes) {}
}

class AMQPEnvelopeException
{
    /** @throws \Error */
    public function getEnvelope() {}
}

class Redis
{
    /** @throws \ValueError */
    public function open($host, $port, $timeout, $persistent_id, $retry_interval, $read_timeout, $context) {}

    /** @throws \ValueError */
    public function popen($host, $port, $timeout, $persistent_id, $retry_interval, $read_timeout, $context) {}

    /** @throws \ValueError */
    public function connect($host, $port, $timeout, $persistent_id, $retry_interval, $read_timeout, $context) {}

    /** @throws \ValueError */
    public function pconnect($host, $port, $timeout, $persistent_id, $retry_interval, $read_timeout, $context) {}

    /**
     * @param scalar|null $value
     * @throws \ErrorException
     * @throws \Error
     */
    public function setOption($option, $value) {}

    /**
     * @param callable(\Redis, string, string): mixed $cb
     * @throws \ErrorException
     */
    public function subscribe($channels, $cb) {}

    /**
     * @param callable(\Redis, string, string): mixed $cb
     * @throws \ErrorException
     */
    public function ssubscribe($channels, $cb) {}

    /**
     * @param callable(\Redis, string, string, string): mixed $cb
     * @throws \ErrorException
     */
    public function psubscribe($patterns, $cb) {}
}

class SNMP
{
    /** @param 0|1|3 $version */
    public function __construct($version, $hostname, $community, $timeout, $retries) {}
}

class Memcache
{
    /** @throws \ArgumentCountError */
    public function connect($host, $port, $timeout, $unused4, $unused5, $unused6, $unused7, $unugsed8) {}

    /** @throws \ArgumentCountError */
    public function pconnect($host, $port, $timeout, $unused4, $unused5, $unused6, $unused7, $unugsed8) {}
}

class mimemessage
{
    /** @throws \TypeError */
    public function enum_uue() {}

    /** @throws \TypeError */
    public function extract_body($mode, $arg) {}

    /** @throws \TypeError */
    public function extract_headers($mode, $arg) {}

    /** @throws \TypeError */
    public function extract_uue($index, $mode, $arg) {}

    /**
     * @param string $mode
     * @throws \TypeError
     */
    public function __construct($mode, $source) {}
}

class ReflectionFunction
{
    /**
     * @throws \ArgumentCountError
     * @throws \TypeError
     */
    public function invoke(...$args) {}

    /**
     * @throws \ArgumentCountError
     * @throws \TypeError
     * @throws \Error
     */
    public function invokeArgs($args) {}
}

class Collator
{
    /**
     * @param array<scalar|null> $array
     * @throws \ErrorException
     */
    public function asort($array, $flags) {}

    /**
     * @param array<scalar|null> $array
     * @throws \ErrorException
     */
    public function sort($array, $flags) {}

    /**
     * @param array<scalar|null> $array
     * @throws \ErrorException
     */
    public function sortWithSortKeys($array) {}
}

class MessageFormatter
{
    /**
     * @param array<scalar|\DateTimeInterface|\IntlCalendar|null> $values
     * @throws \Error
     */
    public function format($values) {}

    /**
     * @param array<scalar|\DateTimeInterface|\IntlCalendar|null> $values
     * @throws \Error
     */
    public function formatMessage($locale, $pattern, $values) {}
}

class RecursiveArrayIterator
{
    /** @throws \TypeError */
    public function getChildren() {}
}

class RecursiveIteratorIterator
{
    /** @throws \TypeError */
    public function callGetChildren() {}
}

class SimpleXMLElement
{
    /** @throws \Error */
    public function current() {}

    /** @throws \Error */
    public function key() {}

    /** @throws \Error */
    public function offsetExists() {}

    /** @throws \Error */
    public function offsetGet() {}

    /** @throws \Error */
    public function offsetSet() {}

    /** @throws \Error */
    public function offsetUnset() {}

    /** @param non-empty-string $qualifiedName */
    public function addChild($qualifiedName, $value, $namespace) {}

    /** @param non-empty-string $qualifiedName */
    public function addAttribute($qualifiedName, $value, $namespace) {}

    /** @param non-empty-string|null $filename */
    public function asXML($filename) {}

    /** @param non-empty-string|null $filename */
    public function saveXML($filename) {}
}

class SplPriorityQueue
{
    /**
     * @param scalar|null|array $priority1
     * @param scalar|null|array $priority2
     * @throws \ErrorException
     */
    public function compare($priority1, $priority2) {}
}

class Memcached
{
    /**
     * @param array<\Stringable|scalar|null> $keys
     * @throws \ErrorException
     */
    public function deleteMulti($keys, $time) {}

    /**
     * @param array<\Stringable|scalar|null> $keys
     * @throws \ErrorException
     */
    public function deleteMultiByKey($server_key, $keys, $time) {}

    /**
     * @param array<\Stringable|scalar|null> $keys
     * @throws \ErrorException
     */
    public function getDelayed($keys, $with_cas, $value_cb) {}

    /**
     * @param array<\Stringable|scalar|null> $keys
     * @throws \ErrorException
     */
    public function getDelayedByKey($server_key, $keys, $with_cas, $value_cb) {}

    /**
     * @param array<\Stringable|scalar|null> $keys
     * @throws \ErrorException
     */
    public function getMulti($keys, $get_flags) {}

    /**
     * @param array<\Stringable|scalar|null> $keys
     * @throws \ErrorException
     */
    public function getMultiByKey($server_key, $keys, $get_flags) {}

    /**
     * @param array<mixed>|scalar|null $value
     * @throws \ErrorException
     */
    public function setOption($option, $value) {}
}

class Imagick
{
    /**
     * @param array<array<mixed>|scalar|null> $color_matrix
     * @throws \ErrorException
     */
    public function colorMatrixImage($color_matrix) {}

    /**
     * @param array<array<mixed>|scalar|null> $arguments
     * @throws \ErrorException
     */
    public function distortImage($distortion, $arguments, $bestfit) {}

    /**
     * @param array<array<mixed>|scalar|null> $parameters
     * @throws \ErrorException
     */
    public function functionImage($function, $parameters, $channel) {}

    /**
     * @param array<array<mixed>|scalar|null> $terms
     * @throws \ErrorException
     */
    public function polynomialImage($terms) {}

    /**
     * @param array<array<mixed>|scalar|null> $factors
     * @throws \ErrorException
     */
    public function setSamplingFactors($factors) {}

    /**
     * @param array<array<mixed>|scalar|null> $arguments
     * @throws \ErrorException
     */
    public function sparseColorImage($sparsecolormethod, $arguments, $channel) {}
}

class ImagickDraw
{
    /**
     * @param array<array<scalar|null>> $coordinates
     * @throws \ErrorException
     */
    public function bezier($coordinates) {}

    /**
     * @param array<array<scalar|null>> $coordinates
     * @throws \ErrorException
     */
    public function polygon($coordinates) {}

    /**
     * @param array<array<scalar|null>> $coordinates
     * @throws \ErrorException
     */
    public function polyline($coordinates) {}

    /**
     * @param array<float|int> $dashes
     * @throws \ErrorException
     */
    public function setStrokeDashArray($dashes) {}
}

class RedisArray
{
    /**
     * @param callable $fn
     * @throws \TypeError
     */
    public function _rehash($fn) {}

    /**
     * @param array<mixed> $options
     * @throws \TypeError
     */
    public function __construct($name_or_hosts, $options) {}
}

class OCILob
{
    /**
     * @param int<0, max>|null $offset
     * @param int<0, max>|null $length
     */
    public function erase($offset, $length) {}

    /**
     * @param int<0, max>|null $offset
     * @param int<0, max>|null $length
     */
    public function export($filename, $offset, $length) {}

    /** @param int<1, max> $length */
    public function read($length) {}

    /** @param int<0, max> $offset */
    public function save($data, $offset) {}

    /** @param int<0, max> $length */
    public function truncate($length) {}

    /**
     * @param int<0, max>|null $offset
     * @param int<0, max>|null $length
     */
    public function writeToFile($filename, $offset, $length) {}
}

class gnupg
{
    /**
     * @param array $options
     * @throws \TypeError
     */
    public function __construct($options) {}
}

class MessagePack
{
    /**
     * @param bool $opt
     * @throws \TypeError
     */
    public function __construct($opt) {}

    /** @throws \ErrorException */
    public function setOption($option, $value) {}

    /**
     * @throws \ErrorException
     * @throws \Error
     * @throws \TypeError
     */
    public function unpack($str, $object) {}
}

class MessagePackUnpacker
{
    /**
     * @param bool $opt
     * @throws \TypeError
     */
    public function __construct($opt) {}

    /**
     * @param string $str
     * @param int $offset
     * @throws \TypeError
     */
    public function execute($str, $offset) {}

    /**
     * @param string $str
     * @throws \TypeError
     */
    public function feed($str) {}

    /** @throws \ErrorException */
    public function setOption($option, $value) {}
}

class ExcimerTimer
{
    /**
     * @param float|int $period
     * @throws \TypeError
     */
    public function setPeriod($period) {}
}

class MemcachePool
{
    /**
     * @param int $tcp_port
     * @param int $udp_port
     * @param scalar $persistent
     * @param int $weight
     * @param float|int $timeout
     * @param int $retry_interval
     * @param scalar $status
     * @throws \TypeError
     */
    public function addserver($host, $tcp_port, $udp_port, $persistent, $weight, $timeout, $retry_interval, $status) {}

    /**
     * @param int $tcp_port
     * @param int $udp_port
     * @param scalar $persistent
     * @param int $weight
     * @param float|int $timeout
     * @param int $retry_interval
     * @throws \TypeError
     */
    public function connect($host, $tcp_port, $udp_port, $persistent, $weight, $timeout, $retry_interval) {}
}


class tidy
{
    /**
     * @param array{}|string|null $config
     * @throws \ValueError
     * @throws \TypeError
     * @throws \Error
     */
    public function parseString($string, $config, $encoding) {}

    /**
     * @param non-empty-string $filename
     * @param array{}|string|null $config
     * @throws \ValueError
     * @throws \TypeError
     * @throws \Error
     */
    public function parseFile($filename, $config, $encoding, $useIncludePath) {}

    /**
     * @param array{}|string|null $config
     * @throws \ValueError
     * @throws \TypeError
     * @throws \Error
     */
    public function repairString($string, $config, $encoding) {}

    /**
     * @param non-empty-string $filename
     * @param array{}|string|null $config
     * @throws \ValueError
     * @throws \TypeError
     * @throws \Error
     */
    public function repairFile($filename, $config, $encoding, $useIncludePath) {}

    /** @throws \Error */
    public function getHtmlVer() {}

    /** @throws \Error */
    public function isXhtml() {}

    /** @throws \Error */
    public function isXml() {}

    /** @throws \ValueError */
    public function getOpt($option) {}

    /** @throws \ValueError */
    public function getOptDoc($option) {}
}

class ReflectionMethod
{
    /**
     * @throws \ArgumentCountError
     * @throws \TypeError
     */
    public function invoke($object, ...$args) {}

    /**
     * @throws \ArgumentCountError
     * @throws \TypeError
     * @throws \Error
     */
    public function invokeArgs($object, $args) {}
}

class RedisCluster
{
    /**
     * @param scalar|null $value
     * @throws \ErrorException
     * @throws \Error
     */
    public function setOption($option, $value) {}
}

class DirectoryIterator
{
    /** @param non-empty-string $directory */
    public function __construct($directory) {}
}

class FilesystemIterator
{
    /** @param non-empty-string $directory */
    public function __construct($directory, $flags) {}
}

class RecursiveDirectoryIterator
{
    /** @param non-empty-string $directory */
    public function __construct($directory, $flags) {}
}

class GlobIterator
{
    /** @param non-empty-string $pattern */
    public function __construct($pattern, $flags) {}
}

class DOMElement
{
    /** @param non-empty-string $qualifiedName */
    public function setAttribute($qualifiedName, $value) {}

    /** @param non-empty-string $qualifiedName */
    public function setAttributeNS($namespace, $qualifiedName, $value) {}
}

class SQLite3
{
    /**
     * @param callable(string, string): mixed $callback
     * @throws \ErrorException
     */
    public function createCollation($name, $callback) {}

    /**
     * @param callable(int, string|null, string|null, string|null, string|null): mixed|null $callback
     * @throws \ErrorException
     */
    public function setAuthorizer($callback) {}
}

class PDO
{
    /**
     * @param callable(string, string): mixed $callback
     * @throws \ErrorException
     */
    public function sqliteCreateCollation($name, $callback) {}

    /** @param non-empty-string $statement */
    public function exec($statement) {}

    /** @param non-empty-string $query */
    public function prepare($query, $options) {}

    /** @param non-empty-string $query */
    public function query($query, $fetchMode, ...$fetchModeArgs) {}

    /**
     * @throws \TypeError
     * @throws \ValueError
     */
    public function setAttribute($attribute, $value) {}
}

class UConverter
{
    /** @param int<0, 5> $reason */
    public function reasonText($reason) {}
}

class ResourceBundle
{
    /** @param int|non-empty-string $index */
    public function get($index, $fallback) {}
}
}

namespace BcMath {

class Number
{
    /** @param int<0, 2147483647>|null $scale */
    public function add($num, $scale) {}

    /** @param int<0, 2147483647>|null $scale */
    public function compare($num, $scale) {}

    /** @param int<0, 2147483647>|null $scale */
    public function div($num, $scale) {}

    /** @param int<0, 2147483647>|null $scale */
    public function divmod($num, $scale) {}

    /** @param int<0, 2147483647>|null $scale */
    public function mod($num, $scale) {}

    /** @param int<0, 2147483647>|null $scale */
    public function mul($num, $scale) {}

    /**
     * @param \BcMath\Number|string|int<0, max> $exponent
     * @param int<0, 2147483647>|null $scale
     */
    public function powmod($exponent, $modulus, $scale) {}

    /** @param int<min, 2147483647> $precision */
    public function round($precision, $mode) {}

    /** @param int<0, 2147483647>|null $scale */
    public function sqrt($scale) {}

    /** @param int<0, 2147483647>|null $scale */
    public function sub($num, $scale) {}
}

}

namespace Dom {

/** @throws \TypeError */
function import_simplexml($node) {}

class DtdNamedNodeMap
{
    /** @param int<0, 2147483647> $index */
    public function item($index) {}
}

class NamedNodeMap
{
    /** @param int<0, 2147483647> $index */
    public function item($index) {}
}

class XMLDocument
{
    /** @param non-empty-string $source */
    public function createFromString($source, $options, $overrideEncoding) {}
}

}

namespace Random {

class Randomizer
{
    /** @param int<1, max> $length */
    public function getBytes($length) {}

    /**
     * @param non-empty-string $string
     * @param int<1, max> $length
     */
    public function getBytesFromString($string, $length) {}

    /** @param non-empty-array $array */
    public function pickArrayKeys($array, $num) {}
}

}

namespace Random\Engine {

class Mt19937
{
    /** @param 0|1 $mode */
    public function __construct($seed, $mode) {}
}

class PcgOneseq128XslRr64
{
    /** @param int<0, max> $advance */
    public function jump($advance) {}
}

}

namespace Brotli {

/**
 * @param int<0, 11> $level
 * @param 0|1|2 $mode
 * @throws \ErrorException
 */
function compress($data, $level, $mode, $dict) {}

/**
 * @param int<0, 11> $level
 * @param 0|1|2 $mode
 * @throws \ErrorException
 */
function compress_init($level, $mode, $dict) {}

/** @throws \ErrorException */
function uncompress($data, $dict) {}

}

namespace Zstd {

/**
 * @param int<1, 22> $level
 * @throws \ErrorException
 */
function compress($data, $level, $dict) {}

/**
 * @param int<1, 22> $level
 * @throws \ErrorException
 */
function compress_dict($data, $dict, $level) {}

/**
 * @param int<1, 22> $level
 * @throws \ErrorException
 */
function compress_init($level, $dict) {}

/**
 * @param int<1, 22> $level
 * @throws \ErrorException
 */
function compress_usingcdict($data, $dict, $level) {}

/** @throws \ErrorException */
function decompress($data, $dict) {}

/** @throws \ErrorException */
function decompress_dict($data, $dict) {}

/** @throws \ErrorException */
function decompress_usingcdict($data, $dict) {}

/** @throws \ErrorException */
function uncompress($data, $dict) {}

/** @throws \ErrorException */
function uncompress_dict($data, $dict) {}

/** @throws \ErrorException */
function uncompress_usingcdict($data, $dict) {}

}

namespace parallel {

/** @throws \parallel\Runtime\Error\IllegalFunction */
function run($task, $argv) {}

class Future
{
    /** @throws \parallel\Future\Error */
    public function __construct() {}
}

class Channel
{
    /**
     * @param int<1, max>|-1 $capacity
     * @throws \TypeError
     */
    public function __construct($capacity) {}
}

}

namespace FFI {

class CType
{
    /** @throws \Error */
    public function __construct() {}
}

}

namespace Swoole\Connection {

class Iterator
{
    /** @throws \Error */
    public function __construct() {}
}

}

namespace Swoole {

class Coroutine
{
    /** @throws \Error */
    public function __construct() {}
}

class Event
{
    /** @throws \Error */
    public function __construct() {}
}

class Runtime
{
    /** @throws \Error */
    public function __construct() {}
}

class Table
{
    /**
     * @param array<array<mixed>|scalar|null> $value
     * @throws \ErrorException
     */
    public function set($key, $value) {}
}

class Timer
{
    /** @throws \Error */
    public function __construct() {}
}

class Client
{
    /**
     * @throws \TypeError
     * @throws \Error
     */
    public function __construct($type, $async, $id) {}

    /** @throws \Error */
    public function getSocket() {}
}

class Server
{
    /** @throws \Error */
    public function __construct($host, $port, $mode, $sock_type) {}
}

class Process
{
    /**
     * @param non-empty-array<int> $cpu_settings
     * @throws \ErrorException
     */
    public function setAffinity($cpu_settings) {}
}

}

namespace Swoole\Coroutine {

class System
{
    /** @throws \Error */
    public function __construct() {}
}

class Client
{
    /**
     * @throws \TypeError
     * @throws \Error
     */
    public function __construct($type) {}
}

}

namespace Uri\WhatWg {

class InvalidUrlException
{
    /** @param list<\Uri\WhatWg\UrlValidationError> $errors */
    public function __construct($message, $errors, $code, $previous) {}
}

}

namespace Ds {

class Set
{
    /** @throws \Error */
    public function offsetExists($offset) {}

    /**
     * @param callable $predicate
     * @throws \TypeError
     */
    public function filter($predicate) {}

    /**
     * @throws \ErrorException
     * @throws \Error
     */
    public function join($glue) {}

    /**
     * @throws \ErrorException
     * @throws \TypeError
     */
    public function sum() {}

    /** @throws \ErrorException */
    public function sort($comparator) {}

    /** @throws \ErrorException */
    public function sorted($comparator) {}
}

class Stack
{
    /** @throws \Error */
    public function offsetExists($offset) {}

    /** @throws \Error */
    public function offsetGet($offset) {}
}

class Queue
{
    /** @throws \Error */
    public function offsetExists($offset) {}

    /** @throws \Error */
    public function offsetGet($offset) {}
}

class Vector
{
    /**
     * @param callable $callback
     * @throws \TypeError
     */
    public function filter($callback) {}

    /**
     * @throws \ErrorException
     * @throws \Error
     */
    public function join($glue) {}

    /**
     * @throws \ErrorException
     * @throws \TypeError
     */
    public function sum() {}

    /** @throws \ErrorException */
    public function sort($comparator) {}

    /** @throws \ErrorException */
    public function sorted($comparator) {}
}

class Map
{
    /**
     * @param callable $callback
     * @throws \TypeError
     */
    public function filter($callback) {}

    /**
     * @throws \ErrorException
     * @throws \TypeError
     */
    public function sum() {}

    /** @throws \ErrorException */
    public function ksort($comparator) {}

    /** @throws \ErrorException */
    public function ksorted($comparator) {}

    /** @throws \ErrorException */
    public function sort($comparator) {}

    /** @throws \ErrorException */
    public function sorted($comparator) {}
}

class Deque
{
    /**
     * @param callable $callback
     * @throws \TypeError
     */
    public function filter($callback) {}

    /**
     * @throws \ErrorException
     * @throws \Error
     */
    public function join($glue) {}

    /**
     * @throws \ErrorException
     * @throws \TypeError
     */
    public function sum() {}

    /** @throws \ErrorException */
    public function sort($comparator) {}

    /** @throws \ErrorException */
    public function sorted($comparator) {}
}

}

namespace MongoDB\Driver\Exception {

class BulkWriteException
{
    /** @throws \Error */
    public function getWriteResult() {}
}

class CommandException
{
    /** @throws \Error */
    public function getResultDocument() {}
}

}

namespace MongoDB\Driver\Monitoring {

/**
 * @param int<0, 6> $level
 * @throws \MongoDB\Driver\Exception\InvalidArgumentException
 */
function mongoc_log($level, $domain, $message) {}

}

namespace RdKafka {

class Message
{
    /** @throws \Error */
    public function errstr() {}
}

class KafkaConsumer
{
    /** @param array<\RdKafka\TopicPartition>|null $topic_partitions */
    public function assign($topic_partitions = null) {}

    /** @param array<\RdKafka\TopicPartition> $topic_partitions */
    public function getCommittedOffsets($topic_partitions, $timeout_ms) {}

    /** @param array<\RdKafka\TopicPartition> $topic_partitions */
    public function incrementalAssign($topic_partitions) {}

    /** @param array<\RdKafka\TopicPartition> $topic_partitions */
    public function incrementalUnassign($topic_partitions) {}

    /** @param array<\RdKafka\TopicPartition> $topic_partitions */
    public function pausePartitions($topic_partitions) {}

    /** @param array<\RdKafka\TopicPartition> $topic_partitions */
    public function resumePartitions($topic_partitions) {}
}

}

namespace {

class RdKafka
{
    /** @param array<\RdKafka\TopicPartition> $topic_partitions */
    public function pausePartitions($topic_partitions) {}

    /** @param array<\RdKafka\TopicPartition> $topic_partitions */
    public function resumePartitions($topic_partitions) {}
}

}

namespace Swoole\Http {

class Response
{
    /** @throws \ArgumentCountError */
    public function create($server, $fd) {}
}

class Cookie
{
    /** @throws \ArgumentCountError */
    public function withDomain($domain) {}

    /** @throws \ArgumentCountError */
    public function withPath($path) {}

    /** @throws \ArgumentCountError */
    public function withPriority($priority) {}

    /** @throws \ArgumentCountError */
    public function withSameSite($sameSite) {}

    /** @throws \ArgumentCountError */
    public function withValue($value) {}
}

}

namespace Swoole\Async {

class Client
{
    /**
     * @throws \TypeError
     * @throws \Error
     */
    public function __construct($type) {}
}

}

namespace Swoole\Process {

class Pool
{
    /** @throws \Error */
    public function __construct($worker_num, $ipc_type, $msgqueue_key, $enable_coroutine) {}
}

}

namespace Swoole\Coroutine\Http {

class Client
{
    /**
     * @param array|string $data
     * @param never $length
     * @throws \TypeError
     * @throws \ValueError
     */
    public function setData($data, $length) {}
}

}

namespace Relay {

class BlessScanIterator
{
    /** @throws \Error */
    public function __construct() {}
}

class Cluster
{
    /**
     * @param int<0, 2147483> $connect_timeout
     * @param int<0, 2147483> $command_timeout
     */
    public function __construct($name, $seeds, $connect_timeout, $command_timeout, $persistent, $auth, $context) {}

    /**
     * @param scalar|null $value
     * @throws \ErrorException
     * @throws \Error
     */
    public function setOption($option, $value) {}
}

class Relay
{
    /**
     * @param int<0, 65535> $port
     * @param int<0, 2147483> $connect_timeout
     * @param int<0, 2147483> $command_timeout
     */
    public function __construct($host, $port, $connect_timeout, $command_timeout, $context, $database) {}

    /**
     * @param scalar|null $value
     * @throws \ErrorException
     * @throws \Error
     */
    public function setOption($option, $value) {}
}

class Sentinel
{
    /**
     * @param int<0, 65535> $port
     * @param int<0, 2147483> $timeout
     * @param int<0, 2147483> $retry_interval
     * @param int<0, 2147483> $read_timeout
     */
    public function __construct($host, $port, $timeout, $persistent, $retry_interval, $read_timeout, $auth, $context) {}
}

class Table
{
    /**
     * @param int<0, max> $from
     * @param null $to
     */
    public static function getMetrics($key, $from, $to, $namespace) {}

    /**
     * @param scalar|null|\Stringable $pattern
     * @throws \ErrorException
     * @throws \Error
     */
    public static function keys($pattern, $namespace) {}

    /**
     * @param int<1, max> $resolution
     * @param int<1, max> $retention
     */
    public static function recordMetrics($key, $resolution, $retention, $metrics, $timestamp, $namespace) {}
}

}

namespace Relay\Cluster {

class FullscanGenerator
{
    /** @throws \Error */
    public function __construct() {}
}

}

namespace Relay\Table {

class FullscanGenerator
{
    /** @throws \Error */
    public function __construct() {}
}

}

namespace Couchbase\Extension {

/** @param resource $connection */
function analyticsDatasetCreate($connection, $datasetName, $bucketName, $options, $spans) {}

/** @param resource $connection */
function analyticsDatasetDrop($connection, $datasetName, $options, $spans) {}

/** @param resource $connection */
function analyticsDatasetGetAll($connection, $options, $spans) {}

/** @param resource $connection */
function analyticsDataverseCreate($connection, $dataverseName, $options, $spans) {}

/** @param resource $connection */
function analyticsDataverseDrop($connection, $dataverseName, $options, $spans) {}

/** @param resource $connection */
function analyticsIndexCreate($connection, $datasetName, $indexName, $fields, $options, $spans) {}

/** @param resource $connection */
function analyticsIndexDrop($connection, $datasetName, $indexName, $options, $spans) {}

/** @param resource $connection */
function analyticsIndexGetAll($connection, $options, $spans) {}

/** @param resource $connection */
function analyticsLinkConnect($connection, $options, $spans) {}

/** @param resource $connection */
function analyticsLinkCreate($connection, $analyticsLink, $options, $spans) {}

/** @param resource $connection */
function analyticsLinkDisconnect($connection, $options, $spans) {}

/** @param resource $connection */
function analyticsLinkDrop($connection, $linkName, $dataverseName, $options, $spans) {}

/** @param resource $connection */
function analyticsLinkGetAll($connection, $options, $spans) {}

/** @param resource $connection */
function analyticsLinkReplace($connection, $analyticsLink, $options, $spans) {}

/** @param resource $connection */
function analyticsPendingMutationsGet($connection, $options, $spans) {}

/** @param resource $connection */
function analyticsQuery($connection, $statement, $options, $spans) {}

/** @param resource $connection */
function authenticatorSet($connection, $authenticator) {}

/** @param resource $connection */
function bucketCreate($connection, $bucketSettings, $options, $spans) {}

/** @param resource $connection */
function bucketDrop($connection, $name, $options, $spans) {}

/** @param resource $connection */
function bucketFlush($connection, $name, $options, $spans) {}

/** @param resource $connection */
function bucketGet($connection, $name, $options, $spans) {}

/** @param resource $connection */
function bucketGetAll($connection, $options, $spans) {}

/** @param resource $connection */
function bucketUpdate($connection, $bucketSettings, $options, $spans) {}

/** @param resource $connection */
function closeBucket($connection, $bucketName) {}

/** @param resource $connection */
function closeConnection($connection) {}

/** @param resource $connection */
function clusterLabels($connection) {}

/** @param resource $connection */
function clusterVersion($connection, $bucketName) {}

/** @param resource $connection */
function collectionCreate($connection, $bucketName, $scopeName, $collectionName, $settings, $options, $spans) {}

/** @param resource $connection */
function collectionDrop($connection, $bucketName, $scopeName, $collectionName, $options, $spans) {}

/** @param resource $connection */
function collectionQueryIndexBuildDeferred($connection, $bucketName, $scopeName, $collectionName, $options, $spans) {}

/** @param resource $connection */
function collectionQueryIndexCreate($connection, $bucketName, $scopeName, $collectionName, $indexName, $fields, $options, $spans) {}

/** @param resource $connection */
function collectionQueryIndexCreatePrimary($connection, $bucketName, $scopeName, $collectionName, $options, $spans) {}

/** @param resource $connection */
function collectionQueryIndexDrop($connection, $bucketName, $scopeName, $collectionName, $indexName, $options, $spans) {}

/** @param resource $connection */
function collectionQueryIndexDropPrimary($connection, $bucketName, $scopeName, $collectionName, $options, $spans) {}

/** @param resource $connection */
function collectionQueryIndexGetAll($connection, $bucketName, $scopeName, $collectionName, $options, $spans) {}

/** @param resource $connection */
function collectionUpdate($connection, $bucketName, $scopeName, $collectionName, $settings, $options, $spans) {}

/** @param resource $connection */
function coreMeterRecordOperationDuration($connection, $duration_us, $tags) {}

/** @param resource $span */
function coreSpanAddTag($span, $key, $value) {}

/** @param resource $connection */
function coreSpanCreate($connection, $name, $parentSpan) {}

/** @param resource $span */
function coreSpanEnd($span) {}

/**
 * @param resource $connection
 * @throws \TypeError
 * @throws \ArgumentCountError
 */
function createDocumentScanResult(mixed $connection, mixed $bucket, mixed $scope, mixed $collection, mixed $scan_type, $options) {}

/**
 * @param resource $transactions
 * @throws \TypeError
 * @throws \ArgumentCountError
 */
function createTransactionContext(mixed $transactions, $configuration) {}

/**
 * @param resource $connection
 * @throws \TypeError
 * @throws \ArgumentCountError
 */
function createTransactions(mixed $connection, $configuration) {}

/** @param resource $connection */
function diagnostics($connection, $reportId, $options) {}

/** @param resource $connection */
function documentAppend($connection, $bucket, $scope, $collection, $id, $value, $options, $spans) {}

/** @param resource $connection */
function documentDecrement($connection, $bucket, $scope, $collection, $id, $options, $spans) {}

/** @param resource $connection */
function documentExists($connection, $bucket, $scope, $collection, $id, $options, $spans) {}

/** @param resource $connection */
function documentGet($connection, $bucket, $scope, $collection, $id, $options, $spans) {}

/** @param resource $connection */
function documentGetAllReplicas($connection, $bucket, $scope, $collection, $id, $options, $spans) {}

/** @param resource $connection */
function documentGetAndLock($connection, $bucket, $scope, $collection, $id, $lockTimeSeconds, $options, $spans) {}

/** @param resource $connection */
function documentGetAndTouch($connection, $bucket, $scope, $collection, $id, $expirySeconds, $options, $spans) {}

/** @param resource $connection */
function documentGetAnyReplica($connection, $bucket, $scope, $collection, $id, $options, $spans) {}

/** @param resource $connection */
function documentGetMulti($connection, $bucket, $scope, $collection, $ids, $options) {}

/** @param resource $connection */
function documentGetReplica($connection, $bucket, $scope, $collection, $id, $strategy, $options, $spans) {}

/** @param resource $connection */
function documentIncrement($connection, $bucket, $scope, $collection, $id, $options, $spans) {}

/** @param resource $connection */
function documentInsert($connection, $bucket, $scope, $collection, $id, $value, $flags, $options, $spans) {}

/** @param resource $connection */
function documentLookupIn($connection, $bucket, $scope, $collection, $id, $specs, $options, $spans) {}

/** @param resource $connection */
function documentLookupInAllReplicas($connection, $bucket, $scope, $collection, $id, $specs, $options, $spans) {}

/** @param resource $connection */
function documentLookupInAnyReplica($connection, $bucket, $scope, $collection, $id, $specs, $options, $spans) {}

/** @param resource $connection */
function documentMutateIn($connection, $bucket, $scope, $collection, $id, $specs, $options, $spans) {}

/** @param resource $connection */
function documentPrepend($connection, $bucket, $scope, $collection, $id, $value, $options, $spans) {}

/** @param resource $connection */
function documentRemove($connection, $bucket, $scope, $collection, $id, $options, $spans) {}

/** @param resource $connection */
function documentRemoveMulti($connection, $bucket, $scope, $collection, $entries, $options) {}

/** @param resource $connection */
function documentReplace($connection, $bucket, $scope, $collection, $id, $value, $flags, $options, $spans) {}

/** @param resource $scan_result */
function documentScanNextItem($scan_result) {}

/** @param resource $connection */
function documentTouch($connection, $bucket, $scope, $collection, $id, $expirySeconds, $options, $spans) {}

/** @param resource $connection */
function documentUnlock($connection, $bucket, $scope, $collection, $id, $cas, $options, $spans) {}

/** @param resource $connection */
function documentUpsert($connection, $bucket, $scope, $collection, $id, $value, $flags, $options, $spans) {}

/** @param resource $connection */
function documentUpsertMulti($connection, $bucket, $scope, $collection, $entries, $options) {}

/** @param resource $connection */
function groupDrop($connection, $name, $options, $spans) {}

/** @param resource $connection */
function groupGet($connection, $name, $options, $spans) {}

/** @param resource $connection */
function groupGetAll($connection, $options, $spans) {}

/** @param resource $connection */
function groupUpsert($connection, $group, $options, $spans) {}

/** @param resource $connection */
function openBucket($connection, $bucketName) {}

/** @param resource $connection */
function passwordChange($connection, $new_password, $options, $spans) {}

/** @param resource $connection */
function ping($connection, $options) {}

/** @param resource $connection */
function query($connection, $statement, $options, $spans) {}

/** @param resource $connection */
function queryIndexBuildDeferred($connection, $bucketName, $options, $spans) {}

/** @param resource $connection */
function queryIndexCreate($connection, $bucketName, $indexName, $fields, $options, $spans) {}

/** @param resource $connection */
function queryIndexCreatePrimary($connection, $bucketName, $options, $spans) {}

/** @param resource $connection */
function queryIndexDrop($connection, $bucketName, $indexName, $options, $spans) {}

/** @param resource $connection */
function queryIndexDropPrimary($connection, $bucketName, $options, $spans) {}

/** @param resource $connection */
function queryIndexGetAll($connection, $bucketName, $options, $spans) {}

/** @param resource $connection */
function replicasConfiguredForBucket($connection, $bucketName) {}

/** @param resource $connection */
function roleGetAll($connection, $options, $spans) {}

/** @param resource $connection */
function scopeCreate($connection, $bucketName, $scopeName, $options, $spans) {}

/** @param resource $connection */
function scopeDrop($connection, $bucketName, $scopeName, $options, $spans) {}

/** @param resource $connection */
function scopeGetAll($connection, $name, $options, $spans) {}

/** @param resource $connection */
function scopeSearchIndexDocumentAnalyze($connection, $bucketName, $scopeName, $indexName, $document, $options, $spans) {}

/** @param resource $connection */
function scopeSearchIndexDrop($connection, $bucketName, $scopeName, $indexName, $options, $spans) {}

/** @param resource $connection */
function scopeSearchIndexGet($connection, $bucketName, $scopeName, $indexName, $options, $spans) {}

/** @param resource $connection */
function scopeSearchIndexGetAll($connection, $bucketName, $scopeName, $options, $spans) {}

/** @param resource $connection */
function scopeSearchIndexGetDocumentsCount($connection, $bucketName, $scopeName, $indexName, $options, $spans) {}

/** @param resource $connection */
function scopeSearchIndexIngestPause($connection, $bucketName, $scopeName, $indexName, $options, $spans) {}

/** @param resource $connection */
function scopeSearchIndexIngestResume($connection, $bucketName, $scopeName, $indexName, $options, $spans) {}

/** @param resource $connection */
function scopeSearchIndexPlanFreeze($connection, $bucketName, $scopeName, $indexName, $options, $spans) {}

/** @param resource $connection */
function scopeSearchIndexPlanUnfreeze($connection, $bucketName, $scopeName, $indexName, $options, $spans) {}

/** @param resource $connection */
function scopeSearchIndexQueryingAllow($connection, $bucketName, $scopeName, $indexName, $options, $spans) {}

/** @param resource $connection */
function scopeSearchIndexQueryingDisallow($connection, $bucketName, $scopeName, $indexName, $options, $spans) {}

/** @param resource $connection */
function scopeSearchIndexUpsert($connection, $bucketName, $scopeName, $index, $options, $spans) {}

/** @param resource $connection */
function searchIndexDocumentAnalyze($connection, $indexName, $document, $options, $spans) {}

/** @param resource $connection */
function searchIndexDrop($connection, $indexName, $options, $spans) {}

/** @param resource $connection */
function searchIndexGet($connection, $indexName, $options, $spans) {}

/** @param resource $connection */
function searchIndexGetAll($connection, $options, $spans) {}

/** @param resource $connection */
function searchIndexGetDocumentsCount($connection, $indexName, $options, $spans) {}

/** @param resource $connection */
function searchIndexIngestPause($connection, $indexName, $options, $spans) {}

/** @param resource $connection */
function searchIndexIngestResume($connection, $indexName, $options, $spans) {}

/** @param resource $connection */
function searchIndexPlanFreeze($connection, $indexName, $options, $spans) {}

/** @param resource $connection */
function searchIndexPlanUnfreeze($connection, $indexName, $options, $spans) {}

/** @param resource $connection */
function searchIndexQueryingAllow($connection, $indexName, $options, $spans) {}

/** @param resource $connection */
function searchIndexQueryingDisallow($connection, $indexName, $options, $spans) {}

/** @param resource $connection */
function searchIndexUpsert($connection, $index, $options, $spans) {}

/** @param resource $connection */
function searchQuery($connection, $indexName, $query, $options, $spans) {}

/** @param resource $transactions */
function transactionCommit($transactions) {}

/** @param resource $transactions */
function transactionGet($transactions, $bucketName, $scopeName, $collectionName, $id) {}

/** @param resource $transactions */
function transactionGetMulti($transactions, $entries, $options) {}

/** @param resource $transactions */
function transactionGetMultiReplicasFromPreferredServerGroup($transactions, $entries, $options) {}

/** @param resource $transactions */
function transactionGetReplicaFromPreferredServerGroup($transactions, $bucketName, $scopeName, $collectionName, $id) {}

/** @param resource $transactions */
function transactionInsert($transactions, $bucketName, $scopeName, $collectionName, $id, $value, $flags) {}

/** @param resource $transactions */
function transactionNewAttempt($transactions) {}

/** @param resource $transactions */
function transactionQuery($transactions, $statement, $options) {}

/** @param resource $transactions */
function transactionRemove($transactions, $document) {}

/** @param resource $transactions */
function transactionReplace($transactions, $document, $value, $flags) {}

/** @param resource $transactions */
function transactionRollback($transactions) {}

/** @param resource $connection */
function userDrop($connection, $name, $options, $spans) {}

/** @param resource $connection */
function userGet($connection, $name, $options, $spans) {}

/** @param resource $connection */
function userGetAll($connection, $options, $spans) {}

/** @param resource $connection */
function userUpsert($connection, $user, $options, $spans) {}

/** @param resource $connection */
function vectorSearch($connection, $indexName, $query, $vector_search, $options, $vector_options, $spans) {}

/** @param resource $connection */
function viewIndexUpsert($connection, $bucketName, $index, $nameSpace, $options, $spans) {}

/** @param resource $connection */
function viewQuery($connection, $bucketName, $designDocumentName, $viewName, $nameSpace, $options, $spans) {}

}

namespace Couchbase\Exception {

class CouchbaseException
{
    /** @param array<mixed> $context */
    public function __construct($message, $code, $previous, $context) {}
}

}

namespace Pdo {

class Sqlite
{
    /**
     * @param callable(string, string): mixed $callback
     * @throws \ErrorException
     */
    public function createCollation($name, $callback) {}

    /**
     * @param callable(int, string|null, string|null, string|null, string|null): mixed|null $callback
     * @throws \ErrorException
     */
    public function setAuthorizer($callback) {}

    /** @throws \ErrorException */
    public function openBlob($table, $column, $rowid, $dbname, $flags) {}
}

}
