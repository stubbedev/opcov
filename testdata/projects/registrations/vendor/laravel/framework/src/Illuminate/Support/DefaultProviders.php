<?php

namespace Illuminate\Support;

class DefaultProviders
{
    /**
     * @var array
     */
    protected $providers;

    public function __construct(?array $providers = null)
    {
        $this->providers = $providers ?: [
            \Illuminate\Auth\AuthServiceProvider::class,
            \Illuminate\Cache\CacheServiceProvider::class,
            \Illuminate\Filesystem\FilesystemServiceProvider::class,
        ];
    }

    /**
     * @return static
     */
    public function merge(array $providers)
    {
        $this->providers = array_merge($this->providers, $providers);

        return new static($this->providers);
    }

    /**
     * @return static
     */
    public function replace(array $replacements)
    {
        $current = $this->providers;

        foreach ($replacements as $from => $to) {
            $key = array_search($from, $current);

            $current = is_int($key) ? array_replace($current, [$key => $to]) : $current;
        }

        return new static(array_values($current));
    }

    /**
     * @return static
     */
    public function except(array $providers)
    {
        return new static(array_values(array_diff($this->providers, $providers)));
    }

    /**
     * @return array
     */
    public function toArray()
    {
        return $this->providers;
    }
}
