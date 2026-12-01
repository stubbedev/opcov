<?php

namespace Illuminate\Support\Traits;

/**
 * @template TKey of array-key
 *
 * @template-covariant TValue
 */
trait EnumeratesValues
{
    /**
     * @return bool
     */
    public function isNotEmpty()
    {
        return ! $this->isEmpty();
    }

    /**
     * @return array<TKey, mixed>
     */
    public function toArray()
    {
        return $this->map(fn ($value) => $value)->all();
    }

    /**
     * @param  callable(TValue, TKey): mixed  $callback
     * @return $this
     */
    public function each(callable $callback)
    {
        foreach ($this as $key => $item) {
            if ($callback($item, $key) === false) {
                break;
            }
        }

        return $this;
    }

    /**
     * @param  (callable(TValue, TKey): bool)|TValue|string  $key
     * @param  mixed  $operator
     * @param  mixed  $value
     * @return static<int<0, 1>, static<TKey, TValue>>
     */
    public function partition($key, $operator = null, $value = null)
    {
        $callback = $this->valueRetriever($key);

        $passed = [];
        $failed = [];

        foreach ($this->getIterator() as $itemKey => $item) {
            if ($callback($item, $itemKey)) {
                $passed[$itemKey] = $item;
            } else {
                $failed[$itemKey] = $item;
            }
        }

        return $this->newInstance([$this->newInstance($passed), $this->newInstance($failed)]);
    }

    /**
     * @param  mixed  $items
     * @return array<TKey, TValue>
     */
    protected function getArrayableItems($items)
    {
        return is_array($items) ? $items : iterator_to_array($items);
    }

    /**
     * @param  mixed  $value
     * @return bool
     */
    protected function useAsCallable($value)
    {
        return ! is_string($value) && is_callable($value);
    }

    /**
     * @param  callable|string|null  $value
     * @return callable
     */
    protected function valueRetriever($value)
    {
        if ($this->useAsCallable($value)) {
            return $value;
        }

        return fn ($item) => is_array($item) ? $item[$value] : $item->{$value};
    }
}
