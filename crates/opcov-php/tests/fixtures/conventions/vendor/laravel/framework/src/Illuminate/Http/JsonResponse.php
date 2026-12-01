<?php

namespace Illuminate\Http;

class JsonResponse
{
    /**
     * @param  mixed  $data
     * @param  int  $status
     * @param  array  $headers
     * @param  int  $options
     * @param  bool  $json
     */
    public function __construct($data = null, $status = 200, $headers = [], $options = 0, $json = false)
    {
    }

    /**
     * @param  mixed  $data
     */
    public function setData($data = []): static
    {
        return $this;
    }
}
