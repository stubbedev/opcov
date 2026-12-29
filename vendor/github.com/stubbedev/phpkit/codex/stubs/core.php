<?php

namespace {

/**
 * @template-covariant TKey
 * @template-covariant TValue
 */
interface Traversable
{
}

/**
 * @template-covariant TKey
 * @template-covariant TValue
 * @extends Traversable<TKey, TValue>
 */
interface Iterator extends Traversable
{
    /** @return TValue */
    public function current(): mixed;

    /** @return TKey */
    public function key(): mixed;
}

/**
 * @template-covariant TKey
 * @template-covariant TValue
 * @extends Traversable<TKey, TValue>
 */
interface IteratorAggregate extends Traversable
{
    /** @return Traversable<TKey, TValue> */
    public function getIterator(): Traversable;
}

/**
 * @template TKey
 * @template TValue
 */
interface ArrayAccess
{
    /** @param TKey $offset */
    public function offsetExists(mixed $offset): bool;

    /**
     * @param TKey $offset
     * @return TValue|null
     */
    public function offsetGet(mixed $offset): mixed;

    /**
     * @param TKey|null $offset
     * @param TValue $value
     */
    public function offsetSet(mixed $offset, mixed $value): void;

    /** @param TKey $offset */
    public function offsetUnset(mixed $offset): void;
}

/**
 * @template-covariant TKey
 * @template-covariant TValue
 * @template TSend
 * @template-covariant TReturn
 * @implements Iterator<TKey, TValue>
 */
final class Generator implements Iterator
{
    /** @return TValue */
    public function current(): mixed {}

    /** @return TKey */
    public function key(): mixed {}

    /**
     * @param TSend $value
     * @return TValue
     */
    public function send(mixed $value): mixed {}

    /** @return TReturn */
    public function getReturn(): mixed {}
}

/**
 * @template TKey of array-key
 * @template TValue
 * @implements ArrayAccess<TKey, TValue>
 * @implements SeekableIterator<TKey, TValue>
 */
class ArrayIterator implements SeekableIterator, ArrayAccess, Serializable, Countable
{
    /** @param array<TKey, TValue>|object $array */
    public function __construct(array|object $array = [], int $flags = 0) {}

    /** @return TValue */
    public function current(): mixed {}

    /** @return TKey */
    public function key(): string|int|null {}

    /** @return array<TKey, TValue> */
    public function getArrayCopy(): array {}
}

/**
 * @template TKey
 * @template TValue
 * @extends Iterator<TKey, TValue>
 */
interface SeekableIterator extends Iterator
{
}

/**
 * @template TKey of array-key
 * @template TValue
 * @implements IteratorAggregate<TKey, TValue>
 * @implements ArrayAccess<TKey, TValue>
 */
class ArrayObject implements IteratorAggregate, ArrayAccess, Serializable, Countable
{
    /** @param array<TKey, TValue>|object $array */
    public function __construct(array|object $array = [], int $flags = 0, string $iteratorClass = ArrayIterator::class) {}

    /** @return ArrayIterator<TKey, TValue> */
    public function getIterator(): Iterator {}

    /** @return array<TKey, TValue> */
    public function getArrayCopy(): array {}
}

/**
 * @template TObject of object
 * @template TData
 * @implements Iterator<int, TObject>
 * @implements ArrayAccess<TObject, TData>
 */
class SplObjectStorage implements Countable, Iterator, Serializable, ArrayAccess
{
    /**
     * @param TObject $object
     * @param TData $info
     */
    public function attach(object $object, mixed $info = null): void {}

    /** @param TObject $object */
    public function detach(object $object): void {}

    /** @param TObject $object */
    public function contains(object $object): bool {}

    /** @return TObject */
    public function current(): object {}

    /** @return TData */
    public function getInfo(): mixed {}

    /** @param TObject $object */
    public function offsetExists($object): bool {}

    /**
     * @param TObject $object
     * @return TData
     */
    public function offsetGet($object): mixed {}

    /**
     * @param TObject|null $object
     * @param TData $info
     */
    public function offsetSet($object, mixed $info = null): void {}

    /** @param TObject $object */
    public function offsetUnset($object): void {}
}

/**
 * @template TValue
 * @implements Iterator<int, TValue>
 * @implements ArrayAccess<int, TValue>
 */
class SplDoublyLinkedList implements Iterator, Countable, ArrayAccess, Serializable
{
    /** @param TValue $value */
    public function push(mixed $value): void {}

    /** @return TValue */
    public function pop(): mixed {}

    /** @return TValue */
    public function shift(): mixed {}

    /** @return TValue */
    public function top(): mixed {}

    /** @return TValue */
    public function bottom(): mixed {}

    /** @return TValue */
    public function current(): mixed {}
}

/**
 * @template TValue
 * @extends SplDoublyLinkedList<TValue>
 */
class SplStack extends SplDoublyLinkedList
{
}

/**
 * @template TValue
 * @implements Iterator<int, TValue>
 */
abstract class SplHeap implements Iterator, Countable
{
    /** @return TValue */
    public function extract(): mixed {}

    /** @param TValue $value */
    public function insert(mixed $value) {}

    /** @return TValue */
    public function top(): mixed {}

    /** @return TValue */
    public function current(): mixed {}
}

/**
 * @template TValue
 * @extends SplHeap<TValue>
 */
class SplMinHeap extends SplHeap
{
    /**
     * @param TValue $value1
     * @param TValue $value2
     */
    protected function compare(mixed $value1, mixed $value2): int {}
}

/**
 * @template TValue
 * @extends SplHeap<TValue>
 */
class SplMaxHeap extends SplHeap
{
    /**
     * @param TValue $value1
     * @param TValue $value2
     */
    protected function compare(mixed $value1, mixed $value2): int {}
}

/**
 * @template TStart
 * @template TResume
 * @template TReturn
 * @template TSuspend
 */
final class Fiber
{
    /**
     * @param TStart ...$args
     * @return TSuspend|null
     */
    public function start(mixed ...$args): mixed {}

    /**
     * @param TResume $value
     * @return TSuspend|null
     */
    public function resume(mixed $value = null): mixed {}

    /** @return TSuspend|null */
    public function throw(Throwable $exception): mixed {}

    /** @return TReturn */
    public function getReturn(): mixed {}
}

/**
 * @template TKey of object
 * @template TValue
 * @implements ArrayAccess<TKey, TValue>
 * @implements IteratorAggregate<TKey, TValue>
 */
final class WeakMap implements ArrayAccess, Countable, IteratorAggregate
{
    /** @return Iterator<TKey, TValue> */
    public function getIterator(): Iterator {}

    /** @param TKey $object */
    public function offsetExists($object): bool {}

    /**
     * @param TKey $object
     * @return TValue
     */
    public function offsetGet($object): mixed {}

    /**
     * @param TKey|null $object
     * @param TValue $value
     */
    public function offsetSet($object, mixed $value): void {}

    /** @param TKey $object */
    public function offsetUnset($object): void {}
}

/**
 * @template TKey
 * @template TValue
 * @param array<TKey, TValue>|Countable $value
 * @return int<0, max>
 */
function count(Countable|array $value, int $mode = COUNT_NORMAL): int {}

/**
 * @template TKey of array-key
 * @param array<TKey, mixed> $array
 * @return list<TKey>
 */
function array_keys(array $array, mixed $filter_value = null, bool $strict = false): array {}

/**
 * @template TValue
 * @param array<array-key, TValue> $array
 * @return list<TValue>
 */
function array_values(array $array): array {}

/**
 * @template TKey of array-key
 * @template TIn
 * @template TOut
 * @param callable(TIn, mixed...): TOut $callback
 * @param array<TKey, TIn> $array
 * @return ($array is list ? list<TOut> : array<TKey, TOut>)
 */
function array_map(?callable $callback, array $array, array ...$arrays): array {}

/** @return true|null */
function newrelic_disable_autorum() {}

/** @param resource|closed-resource $resource */
function get_resource_id($resource): int {}

/** @param resource|closed-resource $resource */
function get_resource_type($resource): string {}

/**
 * @template TKey of array-key
 * @template TValue
 * @param array<TKey, TValue> $array
 * @return array<TKey, TValue>
 */
function array_filter(array $array, ?callable $callback = null, int $mode = 0): array {}

/**
 * @template TKey of array-key
 * @template TValue
 * @param array<TKey, TValue> ...$arrays
 * @return array<TKey, TValue>
 * @no-named-arguments
 */
function array_merge(array ...$arrays): array {}

/** @no-named-arguments */
function array_merge_recursive(array ...$arrays): array {}

/**
 * @template TKey of array-key
 * @template TValue of array-key
 * @param array<TKey, TValue> $array
 * @return array<TValue, TKey>
 */
function array_flip(array $array): array {}

/**
 * @template TKey
 * @template TValue
 * @param Traversable<TKey, TValue>|array<TKey, TValue> $iterator
 * @return array<TKey, TValue>
 */
function iterator_to_array($iterator, bool $preserve_keys = true): array {}

/** @return list<string> */
function explode(string $separator, string $string, int $limit = PHP_INT_MAX): array {}

/** @return list<non-empty-string> */
function str_split(string $string, int $length = 1): array {}

/** @return list<non-empty-string> */
function mb_str_split(string $string, int $length = 1, ?string $encoding = null): array {}

/** @return non-empty-string|false */
function strtok(string $string, ?string $token = null): string|false {}

/**
 * @param Countable|array<mixed> $value
 * @return int<0, max>
 */
function sizeof(Countable|array $value, int $mode = COUNT_NORMAL): int {}

/** @return int<0, max>|false */
function preg_match_all(string $pattern, string $subject, &$matches = null, int $flags = 0, int $offset = 0): int|false {}

/** @return int<0, max> */
function strlen(string $string): int {}

/** @param-out int $still_running */
function curl_multi_exec($multi_handle, &$still_running) {}

/** @return int<0, max> */
function inflate_get_read_len($context) {}

/**
 * @return non-falsy-string|false
 * @pure
 */
function getcwd(): string|false {}

/** @return non-empty-string */
function date_default_timezone_get(): string {}

/**
 * @return ($start is int ? ($end is int ? ($step is int ? non-empty-list<int> : non-empty-list<int|float>) : non-empty-list<int|float|string>) : non-empty-list<int|float|string>)
 */
function range(string|int|float $start, string|int|float $end, int|float $step = 1): array {}

/** @phpstan-assert-if-true int $value */
function is_int(mixed $value): bool {}

/** @phpstan-assert-if-true float $value */
function is_float(mixed $value): bool {}

/** @phpstan-assert-if-true string $value */
function is_string(mixed $value): bool {}

/** @phpstan-assert-if-true bool $value */
function is_bool(mixed $value): bool {}

/** @phpstan-assert-if-true array<mixed, mixed> $value */
function is_array(mixed $value): bool {}

/** @phpstan-assert-if-true object $value */
function is_object(mixed $value): bool {}

/** @phpstan-assert-if-true null $value */
function is_null(mixed $value): bool {}

/** @phpstan-assert-if-true numeric $value */
function is_numeric(mixed $value): bool {}

/** @phpstan-assert-if-true scalar $value */
function is_scalar(mixed $value): bool {}

/** @phpstan-assert-if-true iterable $value */
function is_iterable(mixed $value): bool {}

/** @phpstan-assert-if-true array<array-key, mixed>|\Countable $value */
function is_countable(mixed $value): bool {}

/** @phpstan-assert-if-true int $value */
function is_integer(mixed $value): bool {}

/** @phpstan-assert-if-true int $value */
function is_long(mixed $value): bool {}

/** @phpstan-assert-if-true float $value */
function is_double(mixed $value): bool {}

/**
 * @param-later-invoked-callable $callback
 * @param callable $callback
 * @impure
 */
function register_tick_function(callable $callback, mixed ...$args): bool {}

/** @phpstan-assert-if-true callable $value */
function is_callable(mixed $value, bool $syntax_only = false, &$callable_name = null): bool {}

/** @phpstan-assert-if-true =class-string $class */
function class_exists(string $class, bool $autoload = true): bool {}

/** @phpstan-assert-if-true =class-string $interface */
function interface_exists(string $interface, bool $autoload = true): bool {}

/** @phpstan-assert-if-true =class-string $trait */
function trait_exists(string $trait, bool $autoload = true): bool {}

/** @phpstan-assert-if-true =class-string<\UnitEnum> $enum */
function enum_exists(string $enum, bool $autoload = true): bool {}

class DateTime implements DateTimeInterface
{
    /** @return static */
    public static function createFromInterface(DateTimeInterface $object): DateTime {}

    /** @return static|false */
    public static function createFromFormat(string $format, string $datetime, ?DateTimeZone $timezone = null): DateTime|false {}

    /** @return static|false */
    public function modify(string $modifier): DateTime|false {}

    /** @return static */
    public function add(DateInterval $interval): DateTime {}

    /** @return static */
    public function sub(DateInterval $interval): DateTime {}

    /** @return static */
    public function setDate(int $year, int $month, int $day): DateTime {}

    /** @return static */
    public function setISODate(int $year, int $week, int $dayOfWeek = 1): DateTime {}

    /** @return static */
    public function setTime(int $hour, int $minute, int $second = 0, int $microsecond = 0): DateTime {}

    /** @return static */
    public function setTimestamp(int $timestamp): DateTime {}

    /** @return static */
    public function setTimezone(DateTimeZone $timezone): DateTime {}
}

class DateTimeZone
{
    /** @return list<array{ts: int, time: string, offset: int, isdst: bool, abbr: string}>|false */
    public function getTransitions(int $timestampBegin = PHP_INT_MIN, int $timestampEnd = 2147483647): array|false {}
}

class DateTimeImmutable implements DateTimeInterface
{
    /** @return static */
    public static function createFromInterface(DateTimeInterface $object): DateTimeImmutable {}

    /**
     * @return static|false
     * @psalm-capabilities read-props
     */
    public static function createFromFormat(string $format, string $datetime, ?DateTimeZone $timezone = null): DateTimeImmutable|false {}

    /**
     * @return static|false
     * @psalm-capabilities read-props
     */
    public function modify(string $modifier): DateTimeImmutable|false {}

    /**
     * @return static
     * @psalm-capabilities read-props
     */
    public function add(DateInterval $interval): DateTimeImmutable {}

    /**
     * @return static
     * @psalm-capabilities read-props
     */
    public function sub(DateInterval $interval): DateTimeImmutable {}

    /**
     * @return static
     * @psalm-capabilities read-props
     */
    public function setDate(int $year, int $month, int $day): DateTimeImmutable {}

    /**
     * @return static
     * @psalm-capabilities read-props
     */
    public function setISODate(int $year, int $week, int $dayOfWeek = 1): DateTimeImmutable {}

    /**
     * @return static
     * @psalm-capabilities read-props
     */
    public function setTime(int $hour, int $minute, int $second = 0, int $microsecond = 0): DateTimeImmutable {}

    /**
     * @return static
     * @psalm-capabilities read-props
     */
    public function setTimestamp(int $timestamp): DateTimeImmutable {}

    /**
     * @return static
     * @psalm-capabilities read-props
     */
    public function setTimezone(DateTimeZone $timezone): DateTimeImmutable {}

    /**
     * @return static
     * @psalm-capabilities read-props
     */
    public static function createFromMutable(DateTime $object): DateTimeImmutable {}

    /** @psalm-capabilities read-props */
    public function format(string $format): string {}

    /** @psalm-capabilities read-props */
    public function getTimezone(): DateTimeZone|false {}

    /** @psalm-capabilities read-props */
    public function getOffset(): int {}

    /** @psalm-capabilities read-props */
    public function getTimestamp(): int {}

    /** @psalm-capabilities read-props */
    public function diff(DateTimeInterface $targetObject, bool $absolute = false): DateInterval {}
}

class PDOStatement
{
    /**
     * @return resource|scalar|null
     * @throws PDOException
     */
    public function fetchColumn(int $column = 0): mixed {}
}

class NumberFormatter
{
    /** @return ($type is 3 ? float|false : int|false) */
    public function parse(string $string, int $type = NumberFormatter::TYPE_DOUBLE, &$offset = null): int|float|false {}
}

class IntlChar
{
    /** @param callable(int, int, string): mixed $callback */
    public static function enumCharNames(int|string $start, int|string $end, callable $callback, int $type = IntlChar::UNICODE_CHAR_NAME): ?bool {}

    /** @param callable(int, int, int): mixed $callback */
    public static function enumCharTypes(callable $callback): void {}
}

class ReflectionClass implements Reflector, Stringable
{
    /**
     * @template TParent of object
     * @param class-string<TParent>|ReflectionClass<TParent> $class
     * @phpstan-assert-if-true =self<TParent> $this
     */
    public function isSubclassOf(ReflectionClass|string $class): bool {}

    /**
     * @template TInterface of string
     * @param TInterface|ReflectionClass<object> $interface
     * @phpstan-assert-if-true =class-string<new<TInterface>> $this->getName()
     */
    public function implementsInterface(ReflectionClass|string $interface): bool {}

    /**
     * @template TAttribute of object
     * @return ($name is class-string<TAttribute> ? list<ReflectionAttribute<TAttribute>> : list<ReflectionAttribute<object>>)
     */
    public function getAttributes(?string $name = null, int $flags = 0): array {}

    /** @return int|false */
    public function getStartLine(): int|false {}

    /** @return int|false */
    public function getEndLine(): int|false {}
}

class ReflectionClassConstant implements Reflector, Stringable
{
    /** @var class-string */
    public string $class;

    /** @param class-string|object $class */
    public function __construct(object|string $class, string $constant) {}

    /**
     * @template TAttribute of object
     * @return ($name is class-string<TAttribute> ? list<ReflectionAttribute<TAttribute>> : list<ReflectionAttribute<object>>)
     */
    public function getAttributes(?string $name = null, int $flags = 0): array {}
}

abstract class ReflectionFunctionAbstract implements Reflector, Stringable
{
    /** @return int|false */
    public function getStartLine(): int|false {}

    /** @return int|false */
    public function getEndLine(): int|false {}

    /**
     * @template TAttribute of object
     * @return ($name is class-string<TAttribute> ? list<ReflectionAttribute<TAttribute>> : list<ReflectionAttribute<object>>)
     */
    public function getAttributes(?string $name = null, int $flags = 0): array {}
}

/** @psalm-immutable */
class ReflectionParameter implements Reflector, Stringable
{
    /**
     * @template TAttribute of object
     * @return ($name is class-string<TAttribute> ? list<ReflectionAttribute<TAttribute>> : list<ReflectionAttribute<object>>)
     */
    public function getAttributes(?string $name = null, int $flags = 0): array {}
}

class ReflectionMethod extends ReflectionFunctionAbstract
{
    /** @var class-string */
    public string $class;
}

class ReflectionProperty implements Reflector, Stringable
{
    /** @var class-string */
    public string $class;

    /** @param class-string|object $class */
    public function __construct(object|string $class, string $property) {}

    /**
     * @template TAttribute of object
     * @return ($name is class-string<TAttribute> ? list<ReflectionAttribute<TAttribute>> : list<ReflectionAttribute<object>>)
     */
    public function getAttributes(?string $name = null, int $flags = 0): array {}
}

interface UnitEnum
{
    /** @return list<static> */
    public static function cases(): array;
}

interface BackedEnum extends UnitEnum
{
    /** @return static */
    public static function from(int|string $value): static;

    /** @return static|null */
    public static function tryFrom(int|string $value): ?static;
}

class ReflectionUnionType extends ReflectionType
{
    /** @return array<ReflectionNamedType|ReflectionIntersectionType> */
    public function getTypes(): array {}
}

class ReflectionIntersectionType extends ReflectionType
{
    /** @return array<ReflectionNamedType> */
    public function getTypes(): array {}
}

/**
 * @template-covariant TKey
 * @template-covariant TValue
 * @template TIterator as Iterator<TKey, TValue>
 * @extends FilterIterator<TKey, TValue, TIterator>
 */
class CallbackFilterIterator extends FilterIterator
{
    /** @param Iterator<TKey, TValue> $iterator */
    public function __construct($iterator, $callback) {}
}

/**
 * @template-covariant TKey
 * @template-covariant TValue
 * @template TIterator as RecursiveIterator<TKey, TValue>
 * @extends CallbackFilterIterator<TKey, TValue, TIterator>
 */
class RecursiveCallbackFilterIterator extends CallbackFilterIterator
{
    /** @param RecursiveIterator<TKey, TValue> $iterator */
    public function __construct($iterator, $callback) {}
}

/**
 * @template TKey
 * @template TValue
 * @template TIterator as Iterator<TKey, TValue>
 * @extends FilterIterator<TKey, TValue, TIterator>
 */
class RegexIterator extends FilterIterator
{
}

class Exception implements Throwable
{
    /** @var string */
    protected $message;
}

class DOMElement extends DOMNode
{
    /** @var string */
    public $localName;
}

class DOMDocument extends DOMNode
{
    /** @param non-empty-string $filename */
    public function load(string $filename, int $options = 0) {}

    /** @param non-empty-string $source */
    public function loadXML(string $source, int $options = 0) {}

    /** @param non-empty-string $source */
    public function loadHTML(string $source, int $options = 0) {}

    /** @param non-empty-string $filename */
    public function loadHTMLFile(string $filename, int $options = 0) {}
}

class DOMAttr extends DOMNode
{
    /** @var string */
    public $localName;
}

class SplFileInfo implements Stringable
{
    /** @psalm-capabilities read-props */
    public function getPath() {}

    /** @psalm-capabilities read-props */
    public function getFilename() {}

    /** @psalm-capabilities read-props */
    public function getExtension() {}

    /** @psalm-capabilities read-props */
    public function getBasename() {}

    /** @psalm-capabilities read-props */
    public function getPathname() {}

    /** @psalm-capabilities read-props */
    public function getFileInfo() {}

    /** @psalm-capabilities read-props */
    public function getPathInfo() {}

    /** @psalm-capabilities read-props|io */
    public function getPerms() {}

    /** @psalm-capabilities read-props|io */
    public function getInode() {}

    /** @psalm-capabilities read-props|io */
    public function getSize() {}

    /** @psalm-capabilities read-props|io */
    public function getOwner() {}

    /** @psalm-capabilities read-props|io */
    public function getGroup() {}

    /** @psalm-capabilities read-props|io */
    public function getATime() {}

    /** @psalm-capabilities read-props|io */
    public function getMTime() {}

    /** @psalm-capabilities read-props|io */
    public function getCTime() {}

    /** @psalm-capabilities read-props|io */
    public function getType() {}

    /** @psalm-capabilities read-props|io */
    public function isWritable() {}

    /** @psalm-capabilities read-props|io */
    public function isReadable() {}

    /** @psalm-capabilities read-props|io */
    public function isExecutable() {}

    /** @psalm-capabilities read-props|io */
    public function isFile() {}

    /** @psalm-capabilities read-props|io */
    public function isDir() {}

    /** @psalm-capabilities read-props|io */
    public function isLink() {}

    /** @psalm-capabilities read-props|io */
    public function getLinkTarget() {}

    /** @psalm-capabilities read-props|io */
    public function getRealPath() {}

    /** @psalm-capabilities read-props|io */
    public function openFile() {}
}

class DirectoryIterator extends SplFileInfo implements SeekableIterator
{
    /** @psalm-capabilities read-props */
    public function current() {}

    /**
     * @return int|string
     * @psalm-capabilities read-props
     */
    public function key() {}

    /** @psalm-capabilities read-props */
    public function valid() {}

    /** @psalm-capabilities read-props */
    public function getFilename() {}

    /** @psalm-capabilities read-props */
    public function getExtension() {}

    /** @psalm-capabilities read-props|write-this-props|io */
    public function next() {}

    /** @psalm-capabilities read-props|write-this-props|io */
    public function rewind() {}

    /** @psalm-capabilities read-props|write-this-props|io */
    public function seek() {}
}

class FilesystemIterator extends DirectoryIterator
{
    /** @psalm-capabilities read-props */
    public function current() {}

    /**
     * @return string
     * @psalm-capabilities read-props
     */
    public function key() {}

    /** @psalm-capabilities read-props */
    public function getFlags() {}

    /** @psalm-capabilities read-props|write-this-props */
    public function setFlags() {}

    /** @psalm-capabilities read-props|write-this-props|io */
    public function rewind() {}
}

class RecursiveDirectoryIterator extends FilesystemIterator implements RecursiveIterator
{
    /** @psalm-capabilities read-props */
    public function getSubPath() {}

    /** @psalm-capabilities read-props */
    public function getSubPathname() {}

    /** @psalm-capabilities read-props */
    public function key() {}

    /** @psalm-capabilities read-props|io */
    public function hasChildren() {}

    /** @psalm-capabilities read-props|io */
    public function getChildren() {}
}

/** @return string|null */
function sapi_windows_cp_conv(int|string $in_codepage, int|string $out_codepage, string $subject): ?string {}

/** @return array{timed_out?: bool, blocked?: bool, eof?: bool, unread_bytes: int, stream_type: string, wrapper_type?: string, wrapper_data?: mixed, mode: string, seekable: bool, uri?: string, mediatype?: string, charset?: string, base64?: bool, crypto?: array{protocol: string, cipher_name: string, cipher_bits: int, cipher_version: string, alpn_protocol?: string}} */
function stream_get_meta_data($stream): array {}

/** @return array{notification?: string, options: array<mixed>} */
function stream_context_get_params($context): array {}

/** @return resource|\Brotli\Compress\Context|false */
function brotli_compress_init() {}

/** @return resource|\Brotli\UnCompress\Context|false */
function brotli_uncompress_init() {}

/** @return string|false */
function lzf_compress($data) {}

/** @return array|false */
function mailparse_uudecode_all($fp) {}

/**
 * @param int $port
 * @param bool $tcp_port
 * @param int $persistent
 * @param float $weight
 * @param int $timeout
 * @param bool $retry_interval
 * @param callable|null $status
 */
function memcache_add_server($memcache, $host, $port, $tcp_port, $persistent, $weight, $timeout, $retry_interval, $status, $failure_callback) {}

/** @return ($type is 3 ? float|false : int|false) */
function numfmt_parse(NumberFormatter $formatter, string $string, int $type = NumberFormatter::TYPE_DOUBLE, &$offset = null): int|float|false {}

/** @return ($errors_and_or_warnings is 0|1|2 ? array|null : false) */
function sqlsrv_errors($errors_and_or_warnings = SQLSRV_ERR_ALL) {}

/** @return array|false */
function gnupg_gettrustlist($res, $pattern) {}

/** @param array $options */
function gnupg_init($options) {}

/** @param bool $secret_only */
function gnupg_keyinfo($res, $pattern, $secret_only) {}

/** @return array|false|null */
function gnupg_listsignatures($res, $kyeid) {}

class gnupg
{
    /** @param array $options */
    public function __construct($options) {}

    /** @return array|false */
    public function gettrustlist($pattern) {}

    /** @param bool $secret_only */
    public function keyinfo($pattern, $secret_only) {}

    /** @return array|false|null */
    public function listsignatures($kyeid) {}
}

/** @param callable|null $callback */
function mailparse_msg_extract_part($fp, $msgbody, $callback) {}

/** @param callable|null $callback */
function mailparse_msg_extract_part_file($fp, $filename, $callback) {}

/** @param callable|null $callback */
function mailparse_msg_extract_whole_part_file($fp, $filename, $callback) {}

/**
 * @param string|null $class_name
 * @param array|null $ctor_params
 */
function sqlsrv_fetch_object($stmt, $class_name, $ctor_params, $row, $offset) {}

/**
 * @param string|null $passphrase
 * @param string|null $local_username
 */
function ssh2_auth_hostbased_file($session, $username, $hostname, $pubkeyfile, $privkeyfile, $passphrase, $local_username) {}

/** @param string $passphrase */
function ssh2_auth_pubkey($session, $username, $pubkey, $privkey, $passphrase) {}

/**
 * @param array|null $methods
 * @param array|null $callbacks
 */
function ssh2_connect($host, $port, $methods, $callbacks) {}

/**
 * @param string|null $pty
 * @param array|null $env
 */
function ssh2_exec($session, $command, $pty, $env, $width, $height, $width_height_type) {}

/** @param array|null $env */
function ssh2_shell($session, $termtype, $env, $width, $height, $width_height_type) {}

/** @return object|false */
function swoole_get_object_by_handle(int $handle) {}

/** @return array|false|null */
function swoole_timer_info(int $timer_id) {}

/** @return array|null */
function xhprof_disable() {}

/** @return array<string, string>|null */
function xhprof_sample_disable() {}

class EventBuffer
{
    /** @return string|null */
    public function read($max_bytes) {}

    /** @return string|false */
    public function substr($start, $length) {}
}

class EventHttpRequest
{
    /** @return string|null */
    public function getHost() {}

    /** @return string|null */
    public function getUri() {}
}

class IntlBreakIterator
{
    public function getPartsIterator(int $type = IntlPartsIterator::KEY_SEQUENTIAL) {}
}

class IntlIterator implements Iterator
{
    /** @return int */
    public function key(): mixed {}
}

class EvPeriodic
{
    /**
     * @param null|callable(\EvPeriodic, float): float $reschedule_cb
     * @param callable $callback
     */
    public function __construct($offset, $interval, $reschedule_cb, $callback, $data, $priority) {}

    /**
     * @param null|callable(\EvPeriodic, float): float $reschedule_cb
     * @param callable $callback
     */
    public static function createStopped($offset, $interval, $reschedule_cb, $callback, $data, $priority) {}

    /** @param null|callable(\EvPeriodic, float): float $reschedule_cb */
    public function set($offset, $interval, $reschedule_cb) {}
}

class EvLoop
{
    /**
     * @param null|callable(\EvPeriodic, float): float $reschedule_cb
     * @param callable $callback
     */
    public function periodic($offset, $interval, $reschedule_cb, $callback, $data, $priority) {}
}

class MemcachePool
{
    /** @param float $timeout */
    public function addserver($host, $tcp_port, $udp_port, $persistent, $weight, $timeout, $retry_interval, $status): bool {}

    /** @param callable|null $failure_callback */
    public function setserverparams(string $host, int $tcp_port, float $timeout, int $retry_interval, bool $status, $failure_callback): bool {}
}

class Memcache extends MemcachePool
{
    /**
     * @param float $timeout
     * @param callable|null $failure_callback
     */
    public function addserver($host, $tcp_port, $persistent, $weight, $timeout, $retry_interval, $status, $failure_callback): bool {}
}

class ZMQContext
{
    /** @param null|callable(\ZMQSocket, string|null): mixed $onNewSocket */
    public function getSocket($type, $dsn, $onNewSocket) {}
}

class EvStat
{
    /** @return array|false */
    public function attr() {}
}

class MessagePackUnpacker
{
    /** @param-out int $offset */
    public function execute($str, &$offset) {}
}

class Imagick
{
    /** @return string|false */
    public function getFont() {}

    /** @return array{x: float, y: float, z: float} */
    public function getImageBluePrimary() {}

    /** @return array<int, array{mean: float, minima: float, maxima: float, standardDeviation: float, depth: int}> */
    public function getImageChannelStatistics() {}

    /** @return array{x: float, y: float, z: float} */
    public function getImageGreenPrimary() {}

    /** @return string|false */
    public function getImageProperty() {}

    /** @return array{x: float, y: float, z: float} */
    public function getImageRedPrimary() {}

    /** @return array{x: float, y: float, z: float} */
    public function getImageWhitePoint() {}

    /** @return array{imageName: string, mimetype: string, format: string, units: string, colorSpace: string, type: string, compression: string, fileSize: string, geometry: array{width: int<0, max>, height: int<0, max>}, resolution: array{x: float, y: float}, signature: string, rawOutput?: string} */
    public function identifyImage() {}

    /** @return Imagick */
    public function previewImages() {}

    /** @return array{quantumDepthLong: int<0, max>, quantumDepthString: non-falsy-string} */
    public static function getQuantumDepth() {}
}

class ImagickDraw
{
    /** @return string|false */
    public function getClipPath() {}

    /** @return string|false */
    public function getFont() {}

    /** @return string|false */
    public function getFontFamily() {}

    /** @return int<0, 10> */
    public function getFontStretch() {}

    /** @return int<0, 5> */
    public function getFontStyle() {}

    /** @return int */
    public function getTextDirection() {}

    /** @return string|false */
    public function getTextEncoding() {}
}

class Redis
{
    /** @return array{int, int} */
    public function getTransferredBytes() {}

    /** @return int|false */
    public function getDBNum() {}

    /** @return string|false */
    public function getHost() {}

    /** @return string|false|null */
    public function getPersistentID() {}

    /** @return int|false */
    public function getPort() {}

    /** @return float|false */
    public function getReadTimeout() {}

    /** @return array|false */
    public function sortAsc($key) {}

    /** @return array|false */
    public function sortAscAlpha($key) {}

    /** @return array|false */
    public function sortDesc($key) {}

    /** @return array|false */
    public function sortDescAlpha($key) {}
}

class RedisArray
{
    /** @return array|false */
    public function bgsave() {}
}
}

namespace Grpc {

class Server
{
    /** @return int */
    public function addHttp2Port($addr) {}
}
}

namespace Swoole\Coroutine\Http2 {

class Client
{
    /** @return array|int|null */
    public function stats($key) {}
}
}

namespace BcMath {

class Number
{
    /** @param int|numeric-string $num */
    public function __construct(string|int $num) {}

    /** @return array{\BcMath\Number, \BcMath\Number} */
    public function divmod($num) {}
}
}

namespace parallel {

final class Sync
{
    /** @param string|int|float|bool|null $value */
    public function __construct($value) {}

    /** @return string|int|float|bool|null */
    public function get() {}

    /** @param string|int|float|bool|null $value */
    public function set($value) {}
}
}

namespace Ds {

/** @template TValue */
class Deque
{
    /** @param callable(TValue): bool $callback */
    public function filter(callable $callback) {}
}

/**
 * @template TKey
 * @template TValue
 */
class Map
{
    /** @param callable(TKey, TValue): bool $callback */
    public function filter(callable $callback) {}

    /** @return array|\stdClass */
    public function jsonSerialize() {}
}

/** @template TValue */
interface Sequence
{
    /** @param callable(TValue): bool $callback */
    public function filter(callable $callback);
}

/** @template TValue */
class Set
{
    /** @param callable(TValue): bool $predicate */
    public function filter(callable $predicate) {}
}

/** @template TValue */
class Vector
{
    /** @param callable(TValue): bool $callback */
    public function filter(callable $callback) {}
}
}

namespace Brotli {

/** @return resource|Compress\Context|false */
function compress_init() {}

/** @return resource|UnCompress\Context|false */
function uncompress_init() {}
}

namespace pcov {

/** @return array|null */
function collect() {}

/** @return int|null */
function memory() {}

/** @return array|null */
function waiting() {}
}

namespace Relay {

class Table
{
    /** @throws \Relay\TableMetricsSchemaException */
    public static function recordMetrics() {}
}
}

namespace MongoDB\Driver {

class ClientEncryption
{
    /** @throws \MongoDB\Driver\Exception\InvalidArgumentException|\MongoDB\Driver\Exception\RuntimeException */
    public function addKeyAltName() {}

    /** @throws \MongoDB\Driver\Exception\InvalidArgumentException|\MongoDB\Driver\Exception\RuntimeException */
    public function createDataKey() {}

    /** @throws \MongoDB\Driver\Exception\InvalidArgumentException|\MongoDB\Driver\Exception\RuntimeException */
    public function deleteKey() {}

    /** @throws \MongoDB\Driver\Exception\InvalidArgumentException|\MongoDB\Driver\Exception\RuntimeException */
    public function encrypt() {}

    /** @throws \MongoDB\Driver\Exception\InvalidArgumentException|\MongoDB\Driver\Exception\RuntimeException */
    public function encryptExpression() {}

    /** @throws \MongoDB\Driver\Exception\InvalidArgumentException|\MongoDB\Driver\Exception\RuntimeException */
    public function getKey() {}

    /** @throws \MongoDB\Driver\Exception\InvalidArgumentException|\MongoDB\Driver\Exception\RuntimeException */
    public function getKeyByAltName() {}

    /** @throws \MongoDB\Driver\Exception\InvalidArgumentException|\MongoDB\Driver\Exception\RuntimeException */
    public function getKeys() {}

    /** @throws \MongoDB\Driver\Exception\InvalidArgumentException|\MongoDB\Driver\Exception\RuntimeException */
    public function removeKeyAltName() {}

    /** @throws \MongoDB\Driver\Exception\InvalidArgumentException|\MongoDB\Driver\Exception\RuntimeException */
    public function rewrapManyDataKey() {}
}
}
