<?php

namespace {

/** @param int<1, max> $length */
function array_chunk($array, $length, $preserve_keys) {}

/** @param int<0, max> $count */
function array_fill($start_index, $count, $value) {}

/** @param non-empty-array $array */
function array_rand($array, $num) {}

/** @param 1|2|3|4|5 $option */
function assert_options($option, $value) {}

/**
 * @param int<2, 36> $from_base
 * @param int<2, 36> $to_base
 */
function base_convert($num, $from_base, $to_base) {}

/** @param int<0, 2147483647>|null $scale */
function bcadd($num1, $num2, $scale) {}

/** @param int<0, 2147483647>|null $scale */
function bccomp($num1, $num2, $scale) {}

/** @param int<0, 2147483647>|null $scale */
function bcdiv($num1, $num2, $scale) {}

/** @param int<0, 2147483647>|null $scale */
function bcdivmod($num1, $num2, $scale) {}

/** @param int<0, 2147483647>|null $scale */
function bcmod($num1, $num2, $scale) {}

/** @param int<0, 2147483647>|null $scale */
function bcmul($num1, $num2, $scale) {}

/** @param int<0, 2147483647>|null $scale */
function bcpow($num, $exponent, $scale) {}

/** @param int<0, 2147483647>|null $scale */
function bcpowmod($num, $exponent, $modulus, $scale) {}

/** @param int<min, 2147483647> $precision */
function bcround($num, $precision, $mode) {}

/** @param int<0, 2147483647>|null $scale */
function bcscale($scale) {}

/** @param int<0, 2147483647>|null $scale */
function bcsqrt($num, $scale) {}

/** @param int<0, 2147483647>|null $scale */
function bcsub($num1, $num2, $scale) {}

/** @param non-empty-string $domain */
function bind_textdomain_codeset($domain, $codeset) {}

/** @param non-empty-string $domain */
function bindtextdomain($domain, $directory) {}

/** @param int<1, 9> $block_size */
function bzcompress($data, $block_size, $work_factor) {}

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
 * @param int<1, 2147483646> $month
 * @param int<-2147483648, 2147483647> $day
 * @param int<min, 2147483645> $year
 */
function cal_to_jd($calendar, $month, $day, $year) {}

/** @param int<1, max> $length */
function chunk_split($string, $length, $separator) {}

/** @param 0|1 $mode */
function count($value, $mode) {}

/** @param int<0, 4> $mode */
function count_chars($string, $mode) {}

/** @param non-empty-array $share_options */
function curl_share_init_persistent($share_options) {}

/** @param 0|1|2 $returnFormat */
function date_sunrise($timestamp, $returnFormat, $latitude, $longitude, $zenith, $utcOffset) {}

/** @param 0|1|2 $returnFormat */
function date_sunset($timestamp, $returnFormat, $latitude, $longitude, $zenith, $utcOffset) {}

/**
 * @param non-empty-string $mode
 * @param non-empty-string|null $handler
 * @param int<0, max> $map_size
 * @param int<0, max>|null $flags
 */
function dba_open($path, $mode, $handler, $permission, $map_size, $flags) {}

/**
 * @param non-empty-string $mode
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

/** @param non-empty-string $hostname */
function dns_check_record($hostname, $type) {}

/** @param int<1, 7378697629483820644>|null $year */
function easter_date($year, $mode) {}

/** @param int<1, 7378697629483820644>|null $year */
function easter_days($year, $mode) {}

/** @param non-empty-string $separator */
function explode($separator, $string, $limit) {}

/** @param int<0, 9223372036854775806>|null $length */
function fgetcsv($stream, $length, $separator, $enclosure, $escape) {}

/** @param int<1, max>|null $length */
function fgets($stream, $length) {}

/** @param int<0, max>|null $length */
function file_get_contents($filename, $use_include_path, $context, $offset, $length) {}

/** @param 0|1|2|4|5 $input_type */
function filter_has_var($input_type, $var_name) {}

/** @param 0|1|2|4|5 $type */
function filter_input($type, $var_name, $filter, $options) {}

/** @param 0|1|2|4|5 $type */
function filter_input_array($type, $options, $add_empty) {}

/** @param 1|2|3|5|6|7 $operation */
function flock($stream, $operation, $would_block) {}

/**
 * @param non-empty-string $separator
 * @param non-empty-string $enclosure
 */
function fputcsv($stream, $fields, $separator, $enclosure, $escape, $eol) {}

/** @param int<1, max> $length */
function fread($stream, $length) {}

/** @param int<0, max> $size */
function ftruncate($stream, $size) {}

/** @param int<0, max> $position */
function func_get_arg($position) {}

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
 * @param \GMP|decimal-int-string|int $num2
 * @param 0|1|2 $rounding_mode
 */
function gmp_div($num1, $num2, $rounding_mode) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param \GMP|decimal-int-string|int $num2
 * @param 0|1|2 $rounding_mode
 */
function gmp_div_q($num1, $num2, $rounding_mode) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param \GMP|decimal-int-string|int $num2
 * @param 0|1|2 $rounding_mode
 */
function gmp_div_qr($num1, $num2, $rounding_mode) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param \GMP|decimal-int-string|int $num2
 * @param 0|1|2 $rounding_mode
 */
function gmp_div_r($num1, $num2, $rounding_mode) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param \GMP|decimal-int-string|int $num2
 */
function gmp_divexact($num1, $num2) {}

/**
 * @param \GMP|decimal-int-string|int $num
 * @param int<1, max> $word_size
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

/** @param int<1, max> $word_size */
function gmp_import($data, $word_size, $flags) {}

/** @param decimal-int-string|int $num */
function gmp_init($num, $base) {}

/** @param \GMP|decimal-int-string|int $num */
function gmp_intval($num) {}

/**
 * @param \GMP|decimal-int-string|int $num1
 * @param \GMP|decimal-int-string|int $num2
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
 * @param \GMP|decimal-int-string|int $num2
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
 * @param \GMP|decimal-int-string|int<0, max> $exponent
 * @param \GMP|decimal-int-string|int $modulus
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
 * @param \GMP|decimal-int-string|int $num
 * @param int<1, max> $nth
 */
function gmp_root($num, $nth) {}

/**
 * @param \GMP|decimal-int-string|int $num
 * @param int<1, max> $nth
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

/** @param \GMP|decimal-int-string|int<0, max> $num */
function gmp_sqrt($num) {}

/** @param \GMP|decimal-int-string|int<0, max> $num */
function gmp_sqrtrem($num) {}

/** @param \GMP|decimal-int-string|int $num */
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

/**
 * @param int<0, max> $size
 * @param 0|1|2 $type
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

/** @param int<1, max>|null $length */
function gzgets($stream, $length) {}

/** @param int<0, max> $max_length */
function gzinflate($data, $max_length) {}

/** @param int<1, max> $length */
function gzread($stream, $length) {}

/** @param int<0, max> $max_length */
function gzuncompress($data, $max_length) {}

/** @param non-empty-string $domain */
function idn_to_ascii($domain, $flags, $variant, $idna_info) {}

/** @param non-empty-string $domain */
function idn_to_utf8($domain, $flags, $variant, $idna_info) {}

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
 * @param int<1, max> $width
 * @param int<1, max> $height
 */
function imagecreate($width, $height) {}

/**
 * @param int<1, max> $width
 * @param int<1, max> $height
 */
function imagecreatefromgd2part($filename, $x, $y, $width, $height) {}

/**
 * @param int<1, max> $width
 * @param int<1, max> $height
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

/** @param int<-1, 100> $quality */
function imagejpeg($image, $file, $quality) {}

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

/** @param int<-1, max> $quality */
function imagewebp($image, $file, $quality) {}

/**
 * @param non-empty-string $to
 * @param non-empty-string $subject
 */
function imap_mail($to, $subject, $message, $additional_headers, $cc, $bcc, $return_path) {}

/** @param non-empty-array $bodies */
function imap_mail_compose($envelope, $bodies) {}

/** @param 0|1|2|3|4|5 $flush_mode */
function inflate_add($context, $data, $flush_mode) {}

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

/** @param int<0, 23> $field */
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

/** @param string|int<-2147483648, 2147483647>|null $countryOrRawOffset */
function intltz_create_enumeration($countryOrRawOffset) {}

/**
 * @param 0|1|2 $type
 * @param int<-2147483648, 2147483647>|null $rawOffset
 */
function intltz_create_time_zone_id_enumeration($type, $region, $rawOffset) {}

/** @param int<-2147483648, 2147483647> $offset */
function intltz_get_equivalent_id($timezoneId, $offset) {}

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

/** @param 0|1|2|3|4|5|6|7 $mode */
function mb_convert_case($string, $mode, $encoding) {}

/** @param non-empty-array|non-empty-string|null $from_encoding */
function mb_convert_encoding($string, $to_encoding, $from_encoding) {}

/** @param non-empty-array|non-empty-string $from_encoding */
function mb_convert_variables($to_encoding, $from_encoding, $var, ...$vars) {}

/** @param non-empty-array|non-empty-string|null $encodings */
function mb_detect_encoding($string, $encodings, $strict) {}

/** @param non-empty-array|non-empty-string|null $encoding */
function mb_detect_order($encoding) {}

/** @param 'G'|'P'|'C'|'S'|'I'|'L'|'g'|'p'|'c'|'s'|'i'|'l'|null $type */
function mb_http_input($type) {}

/** @param non-empty-string $string */
function mb_ord($string, $encoding) {}

/** @param int<1, max> $length */
function mb_str_split($string, $length, $encoding) {}

/**
 * @param int<-9223372036854775807, 9223372036854775807> $start
 * @param int<-9223372036854775807, 9223372036854775807>|null $length
 */
function mb_substr($string, $start, $length, $encoding) {}

/** @param non-empty-string $needle */
function mb_substr_count($haystack, $needle, $encoding) {}

/** @param int<0, max> $max_phonemes */
function metaphone($string, $max_phonemes) {}

/** @param int<1, max> $length */
function mhash_keygen_s2k($algo, $password, $salt, $length) {}

/**
 * @param int<0, max> $seconds
 * @param int<0, max> $microseconds
 */
function mysqli_poll($read, $error, $reject, $seconds, $microseconds) {}

/** @param 4|8|16|32|48 $form */
function normalizer_is_normalized($string, $form) {}

/** @param 4|8|16|32|48 $form */
function normalizer_normalize($string, $form) {}

/** @param 0|1|2|3|4 $type */
function numfmt_format($formatter, $num, $type) {}

/** @param 0|1|2|3|4 $type */
function numfmt_parse($formatter, $string, $type, $offset) {}

/** @param non-empty-string $cipher_algo */
function openssl_cipher_iv_length($cipher_algo) {}

/** @param non-empty-string $cipher_algo */
function openssl_cipher_key_length($cipher_algo) {}

/**
 * @param \OpenSSLCertificate|string $certificate
 * @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $private_key
 */
function openssl_cms_sign($input_filename, $output_filename, $certificate, $private_key, $headers, $flags, $encoding, $untrusted_certificates_filename) {}

/** @param non-empty-string $cipher_algo */
function openssl_decrypt($data, $cipher_algo, $passphrase, $options, $iv, $tag, $aad) {}

/** @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $private_key */
function openssl_get_privatekey($private_key, $passphrase) {}

/** @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $public_key */
function openssl_get_publickey($public_key) {}

/** @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $private_key */
function openssl_open($data, $output, $encrypted_key, $private_key, $cipher_algo, $iv) {}

/** @param int<1, max> $key_length */
function openssl_pbkdf2($password, $salt, $key_length, $iterations, $digest_algo) {}

/**
 * @param \OpenSSLCertificate|string $certificate
 * @param \OpenSSLAsymmetricKey|\OpenSSLCertificate|array{mixed, mixed}|string $private_key
 */
function openssl_pkcs7_sign($input_filename, $output_filename, $certificate, $private_key, $headers, $flags, $untrusted_certificates_filename) {}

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

/** @param int<-1, 7> $component */
function parse_url($url, $component) {}

/** @param 'a'|'m'|'n'|'r'|'s'|'v' $mode */
function php_uname($mode) {}

/** @param int<0, 2147483647> $process_id */
function posix_getsid($process_id) {}

/**
 * @param int<0, 2147483647> $process_id
 * @param int<0, 2147483647> $process_group_id
 */
function posix_setpgid($process_id, $process_group_id) {}

/** @param int<1, max> $length */
function random_bytes($length) {}

/** @param non-empty-array|int $lifetime_or_options */
function session_set_cookie_params($lifetime_or_options, $path, $domain, $secure, $httponly) {}

/** @param non-empty-string $name */
function setcookie($name, $value, $expires_or_options, $path, $domain, $secure, $httponly) {}

/** @param non-empty-string $name */
function setrawcookie($name, $value, $expires_or_options, $path, $domain, $secure, $httponly) {}

/** @param 'bool'|'boolean'|'int'|'integer'|'float'|'double'|'string'|'array'|'object'|'null' $type */
function settype($var, $type) {}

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

/** @param 0|1 $mode */
function sizeof($value, $mode) {}

/** @param int<0, 65535> $port */
function socket_bind($socket, $address, $port) {}

/**
 * @param int<-2147483648, 2147483647> $level
 * @param int<-2147483648, 2147483647> $type
 * @param int<0, 2147483647> $num
 */
function socket_cmsg_space($level, $type, $num) {}

/** @param int<0, 65535> $port */
function socket_create_listen($port, $backlog) {}

/** @param 1|2|10 $domain */
function socket_create_pair($domain, $type, $protocol, $pair) {}

/** @param int<-2147483648, 2147483647> $flags */
function socket_recvmsg($socket, $message, $flags) {}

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

/**
 * @param non-empty-string $filter_name
 * @param non-empty-string $class
 */
function stream_filter_register($filter_name, $class) {}

/** @param int<-1, max>|null $length */
function stream_get_contents($stream, $length, $offset) {}

/** @param int<0, max> $length */
function stream_get_line($stream, $length, $ending) {}

/** @param int<1, max> $size */
function stream_set_chunk_size($stream, $size) {}

/** @param int<1, max> $length */
function stream_socket_recvfrom($socket, $length, $flags, $address) {}

/** @param 0|1|2 $mode */
function stream_socket_shutdown($stream, $mode) {}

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

/** @param non-empty-string|null $domain */
function textdomain($domain) {}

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

/** @param non-empty-string $break */
function wordwrap($string, $width, $break, $cut_long_words) {}

/** @param non-empty-string $uri */
function xmlwriter_open_uri($uri) {}

/** @param int<0, max> $max_length */
function zlib_decode($data, $max_length) {}

/**
 * @param -15|15|31 $encoding
 * @param int<-1, 9> $level
 */
function zlib_encode($data, $encoding, $level) {}

/** @param int<1, 6> $format */
function snmp_set_oid_output_format($format) {}

/** @param int<1, 6> $format */
function snmp_set_oid_numeric_print($format) {}

/** @param 0|1|2 $mode */
function pcntl_getpriority($process_id, $mode) {}

/** @param 0|1|2 $mode */
function pcntl_setpriority($priority, $process_id, $mode) {}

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
}

class GMP
{
    /** @param decimal-int-string|int $num */
    public function __construct($num, $base) {}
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

    /** @param int<0, 23> $field */
    public function roll($field, $value) {}

    /**
     * @param int<-2147483648, 2147483647> $year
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
    /** @param 0|1|2|3|4 $type */
    public function format($num, $type) {}

    /** @param 0|1|2|3|4 $type */
    public function parse($string, $type, $offset) {}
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
    /**
     * @param non-empty-string $separator
     * @param non-empty-string $enclosure
     */
    public function fgetcsv($separator, $enclosure, $escape) {}

    /** @param 1|2|3 $operation */
    public function flock($operation, $wouldBlock) {}

    /**
     * @param non-empty-string $separator
     * @param non-empty-string $enclosure
     */
    public function fputcsv($fields, $separator, $enclosure, $escape, $eol) {}

    /** @param int<1, max> $length */
    public function fread($length) {}

    /** @param int<0, max> $size */
    public function ftruncate($size) {}

    /** @param int<0, max> $line */
    public function seek($line) {}

    /**
     * @param non-empty-string $separator
     * @param non-empty-string $enclosure
     */
    public function setCsvControl($separator, $enclosure, $escape) {}

    /** @param int<0, max> $maxLength */
    public function setMaxLineLen($maxLength) {}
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

    /** @param non-empty-string|null $source */
    public function setRelaxNGSchemaSource($source) {}
}

class XMLWriter
{
    /** @param non-empty-string $uri */
    public function openUri($uri) {}

    /** @param non-empty-string $uri */
    public function toUri($uri) {}
}

class ZipArchive
{
    /** @param non-empty-string $filepath */
    public function addFile($filepath, $entryname, $start, $length, $flags) {}

    /** @param non-empty-string $name */
    public function getCommentName($name, $flags) {}

    /** @param non-empty-string $name */
    public function getExternalAttributesName($name, $opsys, $attr, $flags) {}

    /** @param non-empty-string $name */
    public function getFromName($name, $len, $flags) {}

    /** @param non-empty-string $name */
    public function getStream($name) {}

    /** @param non-empty-string $name */
    public function getStreamName($name, $flags) {}

    /** @param non-empty-string $new_name */
    public function renameIndex($index, $new_name) {}

    /**
     * @param non-empty-string $name
     * @param non-empty-string $new_name
     */
    public function renameName($name, $new_name) {}

    /**
     * @param non-empty-string $filepath
     * @param int<0, max> $index
     */
    public function replaceFile($filepath, $index, $start, $length, $flags) {}

    /** @param non-empty-string $name */
    public function setCommentName($name, $comment) {}

    /** @param non-empty-string $name */
    public function setCompressionName($name, $method, $compflags) {}

    /** @param non-empty-string $name */
    public function setEncryptionName($name, $method, $password) {}

    /** @param non-empty-string $name */
    public function setExternalAttributesName($name, $opsys, $attr, $flags) {}

    /** @param non-empty-string $name */
    public function setMtimeName($name, $timestamp, $flags) {}

    /** @param non-empty-string $name */
    public function statName($name, $flags) {}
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
