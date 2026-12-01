<?php

namespace Illuminate\View;

class Factory implements \Illuminate\Contracts\View\Factory
{
    /**
     * @param  string  $view
     * @param  array  $data
     * @param  array  $mergeData
     * @return \Illuminate\View\View
     */
    public function make($view, $data = [], $mergeData = [])
    {
        return new View();
    }

    /**
     * @param  \Illuminate\Contracts\View\View|\Illuminate\Contracts\Support\Htmlable|\Closure|string  $view
     * @param  array  $data
     * @return void
     */
    public function startComponent($view, array $data = [])
    {
    }

    /**
     * @return string
     */
    public function renderComponent()
    {
        return '';
    }

    /**
     * @param  string  $section
     * @param  string|null  $content
     * @return void
     */
    public function startSection($section, $content = null)
    {
    }

    /**
     * @return string
     */
    public function stopSection($overwrite = false)
    {
        return '';
    }

    /**
     * @param  string  $section
     * @param  string  $default
     * @return string
     */
    public function yieldContent($section, $default = '')
    {
        return '';
    }
}
