<?php

namespace Illuminate\Foundation\Testing\Concerns;

use Illuminate\Testing\TestResponse;

trait MakesHttpRequests
{
    /**
     * @return $this
     */
    public function withHeaders(array $headers)
    {
        return $this;
    }

    public function get($uri, array $headers = [])
    {
        return $this->call('GET', $uri);
    }

    public function getJson($uri, array $headers = [], $options = 0)
    {
        return $this->json('GET', $uri, [], $headers, $options);
    }

    public function post($uri, array $data = [], array $headers = [])
    {
        return $this->call('POST', $uri, $data);
    }

    public function postJson($uri, array $data = [], array $headers = [], $options = 0)
    {
        return $this->json('POST', $uri, $data, $headers, $options);
    }

    public function put($uri, array $data = [], array $headers = [])
    {
        return $this->call('PUT', $uri, $data);
    }

    public function putJson($uri, array $data = [], array $headers = [], $options = 0)
    {
        return $this->json('PUT', $uri, $data, $headers, $options);
    }

    public function patch($uri, array $data = [], array $headers = [])
    {
        return $this->call('PATCH', $uri, $data);
    }

    public function delete($uri, array $data = [], array $headers = [])
    {
        return $this->call('DELETE', $uri, $data);
    }

    public function json($method, $uri, array $data = [], array $headers = [], $options = 0)
    {
        return $this->call($method, $uri, []);
    }

    public function call($method, $uri, $parameters = [], $cookies = [], $files = [], $server = [], $content = null)
    {
        return new TestResponse();
    }
}
