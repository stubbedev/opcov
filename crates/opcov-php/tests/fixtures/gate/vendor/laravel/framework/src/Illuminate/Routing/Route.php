<?php

namespace Illuminate\Routing;

class Route
{
    /**
     * @return $this|array
     */
    public function middleware($middleware = null)
    {
        return $this;
    }

    /**
     * @return $this
     */
    public function can($ability, $models = [])
    {
        return $this;
    }
}
